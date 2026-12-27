<script lang="ts">
  import { onMount, tick } from 'svelte';
  import { t } from '../i18n';
  import { apiClient } from '../api';
  import type { DeckQuizDirection, DeckQuizInfo, DeckQuizQuestion, DeckQuizScope } from '../api';
  import { routeStore } from '../router';
  import Page from '../components/ui/Page.svelte';
  import PageHeader from '../components/ui/PageHeader.svelte';
  import Button from '../components/ui/Button.svelte';
  import SegmentedControl from '../components/ui/SegmentedControl.svelte';
  import Skeleton from '../components/ui/Skeleton.svelte';
  import EmptyState from '../components/ui/EmptyState.svelte';
  import { cn } from '../components/ui/utils';
  import { Check, ListChecks, Volume2, X } from '@lucide/svelte';

  /**
   * Deck quiz: a self-check with four-option or typed questions. The page scores the answers itself and
   * sends nothing back, so a guessed option never changes the review schedule. For the same reason the
   * learner may overrule the verdict on a typed answer: a synonym or another spelling can be right too.
   *
   * The three phases are the setup, the questions and the result. Repeating the mistakes asks the same
   * questions again with their options in a new order, so the position of an option is no hint.
   */
  const deckId = $derived($routeStore.params.id || '');

  let info = $state<DeckQuizInfo | null>(null);
  let failed = $state(false);
  let phase = $state<'setup' | 'question' | 'result'>('setup');
  let starting = $state(false);

  let count = $state('10');
  let scope = $state<DeckQuizScope>('all');
  let direction = $state<DeckQuizDirection>('mixed');

  let questions = $state<DeckQuizQuestion[]>([]);
  /** One given answer: the option index (-1 for a typed answer), its text ('' when the learner gave up) and the verdict. */
  interface Answer {
    option: number;
    text: string;
    correct: boolean;
  }
  // A question without an entry is not answered yet.
  let answers = $state<(Answer | undefined)[]>([]);
  let typedText = $state('');
  let index = $state(0);
  let player: HTMLAudioElement | null = null;

  const question = $derived(questions[index] ?? null);
  const given = $derived(answers[index]);
  const answered = $derived(given !== undefined);
  const correctCount = $derived(answers.filter((answer) => answer?.correct).length);
  const mistakes = $derived(
    questions
      .map((item, i) => ({ item, answer: answers[i] }))
      .filter((entry) => !entry.answer?.correct),
  );
  const last = $derived(index >= questions.length - 1);
  // Hearing the word would give it away when the question asks for it.
  const canPlay = $derived(!!question?.audio && (question.direction === 'word' || answered));

  async function loadInfo(): Promise<void> {
    failed = false;
    try {
      info = await apiClient.deckQuizInfo(deckId);
      scope = info.studied > 0 ? 'studied' : 'all';
    } catch {
      failed = true;
    }
  }

  onMount(() => {
    void loadInfo();
    return () => player?.pause();
  });

  function begin(next: DeckQuizQuestion[]): void {
    questions = next;
    answers = [];
    index = 0;
    phase = 'question';
    prepareInput();
  }

  /** Empties the answer field of a typed question and puts the cursor into it. */
  function prepareInput(): void {
    typedText = '';
    void tick().then(() => document.querySelector<HTMLElement>('[data-testid="quiz-input"]')?.focus());
  }

  async function start(): Promise<void> {
    if (starting) return;
    starting = true;
    failed = false;
    try {
      const response = await apiClient.deckQuizQuestions(deckId, { count: Number(count), scope, direction });
      if (response.questions.length === 0) failed = true;
      else begin(response.questions);
    } catch {
      failed = true;
    } finally {
      starting = false;
    }
  }

  function reshuffled(item: DeckQuizQuestion): DeckQuizQuestion {
    if (item.direction === 'typed') return item;
    const correct = item.options[item.answer] ?? '';
    const options = [...item.options];
    for (let i = options.length - 1; i > 0; i--) {
      const j = Math.floor(Math.random() * (i + 1));
      [options[i], options[j]] = [options[j] ?? '', options[i] ?? ''];
    }
    return { ...item, options, answer: options.indexOf(correct) };
  }

  function choose(option: number): void {
    if (phase !== 'question' || !question || answered || option >= question.options.length) return;
    answers[index] = { option, text: question.options[option] ?? '', correct: option === question.answer };
    focusNext();
  }

  /** The control just used becomes disabled or disappears and loses focus; moving it to "next" keeps Enter working. */
  function focusNext(): void {
    void tick().then(() => document.querySelector<HTMLElement>('[data-testid="quiz-next"]')?.focus());
  }

  /**
   * Spelling differences that are not mistakes: letter case, spaces, the apostrophe a phone keyboard inserts, a hyphen
   * written as a space, and the "to" or article a learner puts before a dictionary form.
   */
  function normalized(text: string): string {
    const plain = text.normalize('NFC').toLowerCase().replace(/[’‘ʼ`]/g, "'").replace(/[-‐‑–\s]+/g, ' ').trim();
    return plain.replace(/^(?:to|an?|the) (?=.)/, '');
  }

  function submitTyped(event: SubmitEvent): void {
    event.preventDefault();
    const text = typedText.trim();
    if (!question || answered || text === '') return;
    const correct = question.accepted.some((spelling) => normalized(spelling) === normalized(text));
    answers[index] = { option: -1, text, correct };
    focusNext();
  }

  function giveUp(): void {
    if (!question || answered) return;
    answers[index] = { option: -1, text: '', correct: false };
    focusNext();
  }

  function overrule(): void {
    if (!given) return;
    answers[index] = { ...given, correct: true };
    focusNext();
  }

  function next(): void {
    if (!answered) return;
    player?.pause();
    if (last) phase = 'result';
    else {
      index += 1;
      prepareInput();
    }
  }

  function play(): void {
    if (!question || !canPlay) return;
    player?.pause();
    player = new Audio(question.audio);
    // A rejected play() means the file is missing or the browser refused; the quiz works without sound.
    void player.play()?.catch(() => {});
  }

  function onWindowKey(event: KeyboardEvent): void {
    if (event.defaultPrevented || event.repeat || event.altKey || event.ctrlKey || event.metaKey) return;
    if (phase !== 'question') return;
    if (!answered && question?.direction !== 'typed' && /^[1-4]$/.test(event.key)) {
      event.preventDefault();
      choose(Number(event.key) - 1);
      return;
    }
    // A focused button or link handles Enter itself, so acting here as well would skip a question.
    const target = event.target as HTMLElement | null;
    if (event.key === 'Enter' && answered && !target?.closest?.('button, a')) {
      event.preventDefault();
      next();
    }
  }

  const countOptions = ['10', '20', '50'].map((value) => ({ value, label: value }));
  const scopeOptions = $derived([
    { value: 'studied', label: $t('deck.quiz.scope.studied', { n: info?.studied ?? 0 }) },
    { value: 'all', label: $t('deck.quiz.scope.all', { n: info?.total ?? 0 }) },
  ]);
  const directionOptions = $derived([
    { value: 'mixed', label: $t('deck.quiz.direction.mixed') },
    { value: 'word', label: $t('deck.quiz.direction.word') },
    { value: 'meaning', label: $t('deck.quiz.direction.meaning') },
    { value: 'typed', label: $t('deck.quiz.direction.typed') },
  ]);
</script>

<svelte:window onkeydown={onWindowKey} />

<Page>
  <PageHeader
    title={$t('deck.quiz.open')}
    back={{ href: `/decks/${encodeURIComponent(deckId)}`, label: $t('deck.preview.back'), testId: 'quiz-back-to-deck' }}
    testId="quiz-title"
  />

  <div class="mx-auto max-w-2xl">
    {#if failed && phase === 'setup'}
      <div class="mb-6 rounded-lg border border-border p-6 text-center" role="alert" data-testid="quiz-failed">
        <p class="text-sm text-muted-foreground">{$t('deck.quiz.failed')}</p>
        <Button class="mt-3" variant="outline" onclick={() => void (info ? start() : loadInfo())} testId="quiz-reload">
          {$t('deck.preview.retry')}
        </Button>
      </div>
    {/if}

    {#if !info}
      {#if !failed}<Skeleton testId="quiz-loading" label={$t('deck.quiz.open')} variant="lines" lines={4} />{/if}
    {:else if !info.available}
      <EmptyState testId="quiz-unavailable" icon={ListChecks} text={$t('deck.quiz.unavailable')} />
    {:else if phase === 'setup'}
      <div class="space-y-6" data-testid="quiz-setup">
        <div class="space-y-2">
          <p class="text-sm font-medium">{$t('deck.quiz.count')}</p>
          <SegmentedControl
            value={count}
            options={countOptions}
            ariaLabel={$t('deck.quiz.count')}
            itemTestIdPrefix="quiz-count-"
            onValueChange={(value) => (count = value)}
          />
        </div>
        <div class="space-y-2">
          <p class="text-sm font-medium">{$t('deck.quiz.scope')}</p>
          {#if info.studied > 0}
            <SegmentedControl
              value={scope}
              options={scopeOptions}
              ariaLabel={$t('deck.quiz.scope')}
              itemTestIdPrefix="quiz-scope-"
              onValueChange={(value) => (scope = value as DeckQuizScope)}
            />
          {:else}
            <p class="text-sm text-muted-foreground" data-testid="quiz-scope-none">{$t('deck.quiz.scope.none')}</p>
          {/if}
        </div>
        <div class="space-y-2">
          <p class="text-sm font-medium">{$t('deck.quiz.direction')}</p>
          <!-- Four labelled segments do not fit a phone's width in one row, so they wrap there. -->
          <SegmentedControl
            class="h-auto flex-wrap *:h-7.5"
            value={direction}
            options={directionOptions}
            ariaLabel={$t('deck.quiz.direction')}
            itemTestIdPrefix="quiz-direction-"
            onValueChange={(value) => (direction = value as DeckQuizDirection)}
          />
        </div>
        <div class="space-y-3">
          <Button size="lg" loading={starting} onclick={() => void start()} testId="quiz-start">
            {$t('deck.quiz.start')}
          </Button>
          <p class="text-[13px] text-muted-foreground">{$t('deck.quiz.hint')}</p>
        </div>
      </div>
    {:else if phase === 'question' && question}
      <div data-testid="quiz-question">
        <div class="flex justify-between text-[13px] tabular-nums text-muted-foreground">
          <span data-testid="quiz-progress">{$t('deck.quiz.progress', { current: index + 1, total: questions.length })}</span>
          <span data-testid="quiz-score">{$t('deck.quiz.score', { n: correctCount })}</span>
        </div>
        <div class="flex min-h-32 flex-col items-center justify-center gap-2 py-6 text-center">
          <h2 class="text-2xl font-semibold break-words" data-testid="quiz-prompt">{question.prompt}</h2>
          <div class="flex h-9 items-center gap-2 text-sm text-muted-foreground">
            {#if question.part_of_speech}<span class="italic">{question.part_of_speech}</span>{/if}
            {#if canPlay}
              <Button variant="ghost" size="icon" label={$t('deck.quiz.play')} title={$t('deck.quiz.play')} onclick={play} testId="quiz-play">
                <Volume2 class="size-4" aria-hidden="true" />
              </Button>
            {/if}
          </div>
          {#if question.definition}
            <p class="max-w-prose text-[15px] break-words" data-testid="quiz-definition">{question.definition}</p>
          {/if}
        </div>
        {#if question.direction === 'typed'}
          <form class="flex flex-wrap gap-2" onsubmit={submitTyped}>
            <!-- The browser must not complete, correct or underline the word: that would answer for the learner. -->
            <input
              type="text"
              bind:value={typedText}
              readonly={answered}
              aria-label={$t('deck.quiz.typed.input')}
              placeholder={$t('deck.quiz.typed.input')}
              autocomplete="off"
              autocapitalize="off"
              autocorrect="off"
              spellcheck="false"
              data-testid="quiz-input"
              class={cn(
                'field-input min-w-48 flex-1 text-base',
                given?.correct && 'border-emerald-600 bg-emerald-50 dark:bg-emerald-950/40',
                given && !given.correct && 'border-destructive bg-destructive-soft',
              )}
            />
            {#if !answered}
              <Button size="lg" type="submit" disabled={typedText.trim() === ''} testId="quiz-check">{$t('deck.quiz.typed.check')}</Button>
              <Button size="lg" variant="ghost" onclick={giveUp} testId="quiz-give-up">{$t('deck.quiz.typed.show')}</Button>
            {/if}
          </form>
        {:else}
          <div class="grid gap-2" role="group" aria-label={$t('deck.quiz.options')}>
            {#each question.options as option, i (`${index}:${i}`)}
              {@const right = answered && i === question.answer}
              {@const wrong = answered && i === given?.option && i !== question.answer}
              <button
                type="button"
                disabled={answered}
                data-testid={`quiz-option-${i}`}
                onclick={() => choose(i)}
                class={cn(
                  'flex min-h-12 w-full items-center gap-3 rounded-lg border border-border px-4 py-3 text-left text-[15px] transition-colors',
                  !answered && 'cursor-pointer hover:bg-muted',
                  right && 'border-emerald-600 bg-emerald-50 dark:bg-emerald-950/40',
                  wrong && 'border-destructive bg-destructive-soft',
                  answered && !right && !wrong && 'opacity-60',
                )}
              >
                <span class="w-4 shrink-0 text-[13px] tabular-nums text-muted-foreground" aria-hidden="true">{i + 1}</span>
                <span class="min-w-0 flex-1 break-words">{option}</span>
                {#if right}<Check class="size-4 shrink-0 text-emerald-600 dark:text-emerald-400" aria-hidden="true" />{/if}
                {#if wrong}<X class="size-4 shrink-0 text-destructive-foreground" aria-hidden="true" />{/if}
              </button>
            {/each}
          </div>
        {/if}
        <div class="mt-4 flex min-h-20 items-start justify-between gap-4">
          <div class="min-w-0 text-sm" aria-live="polite" data-testid="quiz-feedback">
            {#if answered}
              <p class="font-medium">
                {given?.correct
                  ? $t('deck.quiz.correct')
                  : $t('deck.quiz.wrong', { answer: question.accepted[0] ?? question.options[question.answer] ?? '' })}
              </p>
              <p class="mt-1 break-words text-muted-foreground">{question.forms} — {question.meaning}</p>
              {#if question.direction === 'typed' && given?.text && !given.correct}
                <Button class="mt-3" variant="outline" onclick={overrule} testId="quiz-overrule">
                  <Check class="size-4" aria-hidden="true" />
                  {$t('deck.quiz.typed.override')}
                </Button>
              {/if}
            {/if}
          </div>
          {#if answered}
            <Button size="lg" class="shrink-0" onclick={next} testId="quiz-next">
              {last ? $t('deck.quiz.finish') : $t('deck.quiz.next')}
            </Button>
          {/if}
        </div>
      </div>
    {:else}
      <div data-testid="quiz-result">
        <p class="text-center text-3xl font-semibold tabular-nums" data-testid="quiz-result-score">
          {$t('deck.quiz.result', {
            correct: correctCount,
            total: questions.length,
            percent: Math.round((correctCount / questions.length) * 100),
          })}
        </p>
        {#if mistakes.length === 0}
          <p class="mt-3 text-center text-sm text-muted-foreground">{$t('deck.quiz.perfect')}</p>
        {:else}
          <h2 class="mt-8 mb-2 text-sm font-medium">{$t('deck.quiz.mistakes')}</h2>
          <ul class="divide-y divide-border rounded-lg border border-border" data-testid="quiz-mistakes">
            {#each mistakes as { item, answer }, i (i)}
              <li class="px-4 py-3 text-sm break-words">
                <p><span class="font-medium">{item.forms}</span> — {item.meaning}</p>
                {#if answer?.text}
                  <p class="mt-1 text-muted-foreground">{$t('deck.quiz.your_answer', { answer: answer.text })}</p>
                {/if}
              </li>
            {/each}
          </ul>
        {/if}
        <div class="mt-6 flex flex-wrap justify-center gap-2">
          {#if mistakes.length > 0}
            <Button size="lg" onclick={() => begin(mistakes.map(({ item }) => reshuffled(item)))} testId="quiz-retry">
              {$t('deck.quiz.retry')}
            </Button>
          {/if}
          <Button size="lg" variant="outline" onclick={() => (phase = 'setup')} testId="quiz-again">
            {$t('deck.quiz.again')}
          </Button>
        </div>
      </div>
    {/if}
  </div>
</Page>

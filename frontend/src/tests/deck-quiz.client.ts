import { describe, it, expect, afterEach, vi } from 'vitest';
import { mount, unmount, flushSync } from 'svelte';
import DeckQuizView from '../lib/views/DeckQuizView.svelte';
import { apiClient } from '../lib/api';
import type { DeckQuizInfo, DeckQuizQuestion } from '../lib/api';
import { routeStore, matchRoute } from '../lib/router';
import { setLocale } from '../lib/i18n';

/** Deck quiz: setup defaults, answering by click and key, the score, and repeating the mistakes. */
describe('deck quiz page', () => {
  let instance: ReturnType<typeof mount> | null = null;
  let target: HTMLElement;

  afterEach(() => {
    if (instance) unmount(instance);
    instance = null;
    document.body.innerHTML = '';
    vi.restoreAllMocks();
  });

  async function flush(): Promise<void> {
    for (let i = 0; i < 20; i++) await Promise.resolve();
    flushSync();
  }

  function question(word: string, direction: 'word' | 'meaning' = 'word'): DeckQuizQuestion {
    return {
      direction,
      prompt: word,
      part_of_speech: 'noun',
      options: [`${word}-a`, `${word}-right`, `${word}-c`, `${word}-d`],
      answer: 1,
      accepted: [],
      definition: '',
      forms: word,
      meaning: `${word}-right; more`,
      audio: '/fm/x/a.mp3',
    };
  }

  async function mountQuiz(info: DeckQuizInfo, questions: DeckQuizQuestion[] = []) {
    setLocale('en');
    window.history.replaceState({}, '', '/decks/d1/quiz');
    routeStore.set(matchRoute('/decks/d1/quiz'));
    target = document.createElement('div');
    document.body.appendChild(target);
    vi.spyOn(apiClient, 'deckQuizInfo').mockResolvedValue(info);
    const draw = vi.spyOn(apiClient, 'deckQuizQuestions').mockResolvedValue({ questions });
    instance = mount(DeckQuizView, { target });
    await flush();
    return draw;
  }

  const el = (id: string) => target.querySelector<HTMLElement>(`[data-testid="${id}"]`);
  const text = (id: string) => el(id)?.textContent?.trim() ?? '';

  async function click(id: string): Promise<void> {
    el(id)!.click();
    await flush();
  }

  async function press(key: string): Promise<void> {
    window.dispatchEvent(new KeyboardEvent('keydown', { key, bubbles: true }));
    await flush();
  }

  it('asks about studied words by default and about the whole deck when none is studied', async () => {
    let draw = await mountQuiz({ available: true, total: 9, studied: 3 }, [question('cat')]);
    await click('quiz-start');
    expect(draw).toHaveBeenCalledWith('d1', { count: 10, scope: 'studied', direction: 'mixed' });
    unmount(instance!);
    vi.restoreAllMocks();

    draw = await mountQuiz({ available: true, total: 9, studied: 0 }, [question('cat')]);
    expect(el('quiz-scope-none')).not.toBeNull();
    await click('quiz-start');
    expect(draw).toHaveBeenCalledWith('d1', { count: 10, scope: 'all', direction: 'mixed' });
  });

  it('scores the answers, lists the mistakes and repeats only them', async () => {
    await mountQuiz({ available: true, total: 9, studied: 0 }, [question('cat'), question('dog')]);
    await click('quiz-start');
    expect(text('quiz-progress')).toBe('Question 1 of 2');

    await press('Enter');
    expect(text('quiz-progress'), 'Enter before answering must not skip').toBe('Question 1 of 2');
    await press('2');
    expect(text('quiz-score')).toBe('Correct: 1');
    await press('1');
    expect(text('quiz-score'), 'an answer is final').toBe('Correct: 1');
    await press('Enter');

    await click('quiz-option-0');
    expect(text('quiz-feedback')).toContain('Correct answer: dog-right');
    await click('quiz-next');
    expect(text('quiz-result-score')).toBe('1 of 2 (50%)');
    expect(text('quiz-mistakes')).toContain('dog');
    expect(text('quiz-mistakes')).not.toContain('cat');
    expect(text('quiz-mistakes')).toContain('Your answer: dog-a');

    await click('quiz-retry');
    expect(text('quiz-progress')).toBe('Question 1 of 1');
    const right = [0, 1, 2, 3].find((i) => text(`quiz-option-${i}`).includes('dog-right'));
    await click(`quiz-option-${right}`);
    await click('quiz-next');
    expect(text('quiz-result-score')).toBe('1 of 1 (100%)');
    expect(el('quiz-retry')).toBeNull();
  });

  it('offers the pronunciation only when it does not reveal the answer', async () => {
    await mountQuiz({ available: true, total: 9, studied: 0 }, [question('cat', 'meaning'), question('dog')]);
    await click('quiz-start');
    expect(el('quiz-play')).toBeNull();
    await press('2');
    expect(el('quiz-play')).not.toBeNull();
    await press('Enter');
    expect(el('quiz-play')).not.toBeNull();
  });

  function typedQuestion(word: string, accepted = [word]): DeckQuizQuestion {
    return { ...question(word), direction: 'typed', prompt: `${word}-meaning`, options: [], answer: 0, accepted, definition: `about ___ ${word.length}` };
  }

  async function type(value: string): Promise<void> {
    const input = el('quiz-input') as HTMLInputElement;
    input.value = value;
    input.dispatchEvent(new Event('input', { bubbles: true }));
    await flush();
    input.form!.dispatchEvent(new SubmitEvent('submit', { bubbles: true, cancelable: true }));
    await flush();
  }

  it('shows the translation with the definition and checks the typed word', async () => {
    const draw = await mountQuiz({ available: true, total: 9, studied: 0 }, [
      typedQuestion('well-known'),
      typedQuestion("o'clock"),
      typedQuestion('am/are', ['am/are', 'am', 'are']),
      typedQuestion('to'),
      typedQuestion('cat'),
    ]);
    await click('quiz-direction-typed');
    await click('quiz-start');
    expect(draw).toHaveBeenCalledWith('d1', { count: 10, scope: 'all', direction: 'typed' });
    expect(text('quiz-prompt')).toBe('well-known-meaning');
    expect(text('quiz-definition')).toBe('about ___ 10');
    expect(el('quiz-play'), 'the sound would give the word away').toBeNull();
    expect(document.activeElement).toBe(el('quiz-input'));

    await type('   ');
    expect(el('quiz-next'), 'an empty answer is not an answer').toBeNull();
    await press('1');
    expect(el('quiz-next'), 'a digit is text here, not an option').toBeNull();

    for (const [i, answer] of [' Well known ', 'O’clock', 'ARE', 'to', 'the cat'].entries()) {
      await type(answer);
      expect(text('quiz-score'), answer).toBe(`Correct: ${i + 1}`);
      expect(el('quiz-overrule')).toBeNull();
      await click('quiz-next');
    }
    expect(text('quiz-result-score')).toBe('5 of 5 (100%)');
  });

  it('lets the learner mark a rejected typed answer as correct', async () => {
    await mountQuiz({ available: true, total: 9, studied: 0 }, [typedQuestion('flat'), typedQuestion('dog'), typedQuestion('cup')]);
    await click('quiz-start');
    await type('apartment');
    expect(text('quiz-feedback')).toContain('Correct answer: flat');
    expect(text('quiz-score')).toBe('Correct: 0');
    await click('quiz-overrule');
    expect(text('quiz-score')).toBe('Correct: 1');
    expect(el('quiz-overrule')).toBeNull();
    expect(document.activeElement).toBe(el('quiz-next'));
    await click('quiz-next');

    expect((el('quiz-input') as HTMLInputElement).value, 'the field starts empty').toBe('');
    await type('dgo');
    await click('quiz-next');
    await click('quiz-give-up');
    expect(text('quiz-feedback')).toContain('Correct answer: cup');
    expect(el('quiz-overrule'), 'nothing was typed, so there is nothing to overrule').toBeNull();
    await click('quiz-next');

    expect(text('quiz-result-score')).toBe('1 of 3 (33%)');
    expect(text('quiz-mistakes')).not.toContain('flat');
    expect(text('quiz-mistakes')).toContain('Your answer: dgo');
    await click('quiz-retry');
    expect(text('quiz-progress')).toBe('Question 1 of 2');
    await type('dog');
    expect(text('quiz-score')).toBe('Correct: 1');
  });

  it('explains an unsuitable deck and a failed request', async () => {
    await mountQuiz({ available: false, total: 2, studied: 0 });
    expect(el('quiz-unavailable')).not.toBeNull();
    expect(el('quiz-start')).toBeNull();
    unmount(instance!);

    const draw = await mountQuiz({ available: true, total: 9, studied: 0 });
    draw.mockRejectedValue(new Error('offline'));
    await click('quiz-start');
    expect(el('quiz-failed')).not.toBeNull();
    expect(el('quiz-setup')).not.toBeNull();
  });
});

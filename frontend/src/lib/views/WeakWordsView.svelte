<script lang="ts">
  import { onMount } from 'svelte';
  import { t, localeStore } from '../i18n';
  import { formatNumber } from '../format';
  import { apiClient } from '../api';
  import type { WeakWordsPeriod, WeakWordsResponse } from '../api';
  import { routeStore } from '../router';
  import Page from '../components/ui/Page.svelte';
  import PageHeader from '../components/ui/PageHeader.svelte';
  import SegmentedControl from '../components/ui/SegmentedControl.svelte';
  import Badge from '../components/ui/Badge.svelte';
  import Button from '../components/ui/Button.svelte';
  import EmptyState from '../components/ui/EmptyState.svelte';
  import Pager from '../components/ui/Pager.svelte';
  import Skeleton from '../components/ui/Skeleton.svelte';
  import { listClasses } from '../components/ui/variants';
  import { cn } from '../components/ui/utils';
  import { BookOpenCheck, Check } from '@lucide/svelte';

  /**
   * Words the learner rated below Easy, for reading only: no row is a link or a control, so scanning the list cannot
   * grade, edit or reschedule anything. /weak-words covers every deck and /decks/:id/weak-words covers one.
   */

  const RATINGS = [1, 2, 3];
  const RATING_VARIANT = { 1: 'danger', 2: 'warning', 3: 'success' } as const;

  const deckId = $derived($routeStore.params.id || undefined);
  let period = $state<WeakWordsPeriod>('today');
  let ratings = $state<number[]>([...RATINGS]);
  let list = $state<WeakWordsResponse | null>(null);
  let loading = $state(true);
  let failed = $state(false);
  // Discards a response that belongs to an older filter.
  let requestToken = 0;

  const pages = $derived(list ? Math.ceil(list.total / list.per_page) : 0);

  async function load(page = 1): Promise<void> {
    const token = ++requestToken;
    loading = true;
    failed = false;
    try {
      const response = await apiClient.weakWords({ deckId, period, ratings, page });
      if (token === requestToken) list = response;
    } catch {
      if (token === requestToken) failed = true;
    } finally {
      if (token === requestToken) loading = false;
    }
  }

  onMount(() => void load());

  function changePeriod(value: string): void {
    period = value === 'all' ? 'all' : 'today';
    // The counts and rows of the other period must not show under the new label while it loads.
    list = null;
    void load();
  }

  /** The last selected rating stays on: with none selected the list would always be empty. */
  function toggleRating(rating: number): void {
    const next = ratings.includes(rating) ? ratings.filter((item) => item !== rating) : [...ratings, rating].sort();
    if (next.length === 0) return;
    ratings = next;
    void load();
  }

  async function changePage(page: number): Promise<void> {
    await load(page);
    window.scrollTo({ top: 0 });
  }

  function emptyText(): string {
    if (ratings.length < RATINGS.length) return $t('weak.empty.filtered');
    return $t(period === 'today' ? 'weak.empty.today' : 'weak.empty.all');
  }
</script>

<svelte:head><title>{$t('weak.title')} · {$t('app.name')}</title></svelte:head>

<Page>
  <PageHeader
    title={$t('weak.title')}
    description={$t(period === 'today' ? 'weak.hint.today' : 'weak.hint.all')}
    back={deckId
      ? { href: `/decks/${encodeURIComponent(deckId)}`, label: $t('deck.preview.back'), testId: 'weak-back' }
      : { href: '/', label: $t('review.home'), testId: 'weak-back' }}
    testId="weak-title"
  />

  <div class="mb-4 flex flex-wrap items-center gap-3">
    <SegmentedControl
      value={period}
      options={[
        { value: 'today', label: $t('weak.period.today') },
        { value: 'all', label: $t('weak.period.all') },
      ]}
      onValueChange={changePeriod}
      ariaLabel={$t('weak.period')}
      itemTestIdPrefix="weak-period-"
    />
    <div class="flex flex-wrap gap-2" role="group" aria-label={$t('weak.ratings')}>
      {#each RATINGS as rating (rating)}
        {@const on = ratings.includes(rating)}
        <button
          type="button"
          aria-pressed={on}
          data-testid={`weak-rating-${rating}`}
          onclick={() => toggleRating(rating)}
          class={cn(
            'inline-flex h-8.5 cursor-pointer items-center gap-1.5 rounded-md border px-3 text-[13px] font-medium transition-colors hover:bg-muted',
            on ? 'border-foreground/40 text-foreground' : 'border-input text-muted-foreground',
          )}
        >
          {#if on}<Check class="size-3.5" aria-hidden="true" />{/if}
          <span>{$t(`review.rating.${rating}`)}</span>
          {#if list}<span class="tabular-nums text-muted-foreground">{formatNumber(list.counts[rating] ?? 0, $localeStore)}</span>{/if}
        </button>
      {/each}
    </div>
  </div>

  {#if failed}
    <div class="rounded-lg border border-border p-6 text-center" data-testid="weak-failed">
      <p class="text-sm text-muted-foreground">{$t('weak.failed')}</p>
      <Button class="mt-3" variant="outline" onclick={() => void load()} testId="weak-retry">{$t('common.retry')}</Button>
    </div>
  {:else if !list}
    <Skeleton testId="weak-loading" label={$t('review.loading')} variant="lines" lines={6} />
  {:else if list.words.length === 0}
    <EmptyState testId="weak-empty" icon={BookOpenCheck} text={emptyText()} />
  {:else}
    <ul class={listClasses.root} data-testid="weak-list" aria-busy={loading}>
      {#each list.words as word (word.note_id)}
        <li
          class="grid grid-cols-[minmax(0,1fr)_auto] items-baseline gap-x-4 gap-y-0.5 border-b border-border px-4 py-2.5 last:border-b-0 sm:grid-cols-[minmax(0,2fr)_minmax(0,3fr)_auto]"
        >
          <p class="min-w-0 break-words">
            <span class="font-medium text-foreground">{word.word || '—'}</span>
            {#if word.part_of_speech}<span class="ms-1.5 text-xs text-muted-foreground">{word.part_of_speech}</span>{/if}
          </p>
          <p class="min-w-0 break-words text-sm text-foreground/80 max-sm:order-last max-sm:col-span-full">{word.meaning}</p>
          <Badge variant={RATING_VARIANT[word.rating]}>{$t(`review.rating.${word.rating}`)}</Badge>
        </li>
      {/each}
    </ul>
    {#if pages > 1}
      <Pager page={list.page} {pages} onPage={(page) => void changePage(page)} testIdPrefix="weak" />
    {/if}
  {/if}
</Page>

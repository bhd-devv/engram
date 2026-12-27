import { describe, it, expect, afterEach, vi } from 'vitest';
import { mount, unmount, flushSync } from 'svelte';
import WeakWordsView from '../lib/views/WeakWordsView.svelte';
import HomeView from '../lib/views/HomeView.svelte';
import { apiClient } from '../lib/api';
import type { ApiClient, Deck, StatsSummary, WeakWordsResponse } from '../lib/api';
import { routeStore, matchRoute } from '../lib/router';
import { setLocale } from '../lib/i18n';

/** Weak words: the filters sent to the server, the read-only rows, and the entries on the home page. */
describe('weak words', () => {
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

  const response: WeakWordsResponse = {
    words: [
      { note_id: 'n1', word: 'ability', part_of_speech: 'noun', meaning: 'skill', rating: 1 },
      { note_id: 'n2', word: 'able', part_of_speech: '', meaning: 'can', rating: 3 },
    ],
    counts: { 1: 1, 2: 0, 3: 1 },
    total: 2,
    page: 1,
    per_page: 100,
  };

  const el = (id: string) => target.querySelector<HTMLElement>(`[data-testid="${id}"]`);

  async function click(id: string): Promise<void> {
    el(id)!.click();
    await flush();
  }

  async function mountView(path: string, body: WeakWordsResponse = response) {
    setLocale('en');
    routeStore.set(matchRoute(path));
    target = document.createElement('div');
    document.body.appendChild(target);
    const list = vi.spyOn(apiClient, 'weakWords').mockResolvedValue(body);
    instance = mount(WeakWordsView, { target });
    await flush();
    return list;
  }

  it('opens on today with every rating and lists rows without any control', async () => {
    const list = await mountView('/weak-words');
    expect(list).toHaveBeenCalledWith({ deckId: undefined, period: 'today', ratings: [1, 2, 3], page: 1 });
    expect(el('weak-list')?.textContent).toMatch(/ability\s*noun\s*skill\s*Again\s*able\s*can\s*Good/);
    expect(el('weak-list')?.querySelectorAll('a, button, input')).toHaveLength(0);
  });

  it('sends the period, the ratings and the deck, and keeps the last rating on', async () => {
    const list = await mountView('/decks/d1/weak-words');
    await click('weak-period-all');
    expect(list).toHaveBeenLastCalledWith({ deckId: 'd1', period: 'all', ratings: [1, 2, 3], page: 1 });
    await click('weak-rating-3');
    await click('weak-rating-2');
    expect(list).toHaveBeenLastCalledWith({ deckId: 'd1', period: 'all', ratings: [1], page: 1 });
    const calls = list.mock.calls.length;
    await click('weak-rating-1');
    expect(list).toHaveBeenCalledTimes(calls);
    expect(el('weak-rating-1')?.getAttribute('aria-pressed')).toBe('true');
  });

  it('pages through a long list and explains an empty one', async () => {
    const list = await mountView('/weak-words', { ...response, total: 101 });
    vi.spyOn(window, 'scrollTo').mockImplementation(() => {});
    await click('weak-next');
    expect(list).toHaveBeenLastCalledWith(expect.objectContaining({ page: 2 }));
    list.mockResolvedValue({ ...response, words: [], total: 0 });
    await click('weak-period-all');
    expect(el('weak-empty')).not.toBeNull();
  });

  it('offers a retry after a failed load', async () => {
    const list = await mountView('/weak-words');
    list.mockRejectedValueOnce(new Error('offline'));
    await click('weak-period-all');
    expect(el('weak-failed')).not.toBeNull();
    await click('weak-retry');
    expect(el('weak-list')).not.toBeNull();
  });

  it.each([
    { due: 0, remaining: 7, offered: true },
    { due: 0, remaining: 0, offered: false },
    { due: 3, remaining: 7, offered: false },
  ])('home offers another batch only when today is done and new cards remain: %o', async ({ due, remaining, offered }) => {
    setLocale('en');
    target = document.createElement('div');
    document.body.appendChild(target);
    const client = {
      getStatsSummary: vi.fn().mockResolvedValue({ due, new_available: 0, retention_total: 0 } as StatsSummary),
      getDecks: vi.fn().mockResolvedValue({ decks: [{ id: 'd1', name: 'Words', paused: false } as Deck] }),
      getDeckQueueCounts: vi.fn().mockResolvedValue({
        decks: [{ deck_id: 'd1', new_count: 0, review_count: due, studied_count: 1, remaining_count: remaining }],
      }),
    } as unknown as ApiClient;
    instance = mount(HomeView, { target, props: { client } });
    await flush();
    expect(el('home-weak-words')?.getAttribute('href')).toBe('/weak-words');
    expect(el('home-extra-new') !== null).toBe(offered);
  });
});

import { describe, it, expect, afterEach, vi } from 'vitest';
import { mount, unmount, flushSync } from 'svelte';
import ReviewView from '../lib/views/ReviewView.svelte';
import type { ApiClient, DueCard } from '../lib/api';
import { setLocale } from '../lib/i18n';
import { faces } from './card-face-fixture';

/** The arrows look at other queued cards. They must never write progress, and grading must follow the browsed order. */
describe('ReviewView browsing', () => {
  let instance: ReturnType<typeof mount> | null = null;

  afterEach(() => {
    if (instance) unmount(instance);
    instance = null;
    document.body.innerHTML = '';
    vi.restoreAllMocks();
    window.history.replaceState({}, '', '/');
  });

  async function flush(): Promise<void> {
    for (let i = 0; i < 20; i++) await Promise.resolve();
    flushSync();
  }

  function card(id: string, version = 0): DueCard {
    return {
      card_id: id,
      note_id: `n-${id}`,
      deck_id: 'd1',
      state: 'new',
      due_at: '',
      retrievability: 0,
      fields: { front: id, back: 'A' },
      tags: [],
      template: 'forward',
      version,
      answer_control: null,
      machine_graded: false,
      field_order: ['front', 'back'],
    };
  }

  async function setup(ids: string[], replies: unknown[] = []) {
    setLocale('en');
    window.history.replaceState({}, '', '/review?deck=d1');
    const submitSelfReview = vi.fn();
    for (const reply of replies) submitSelfReview.mockResolvedValueOnce(reply);
    const undoReview = vi.fn();
    const buryReview = vi.fn();
    const client = {
      getDueCards: vi.fn().mockResolvedValue({ cards: ids.map((id) => card(id)) }),
      renderReviewCard: vi.fn().mockImplementation(({ card_id }: { card_id: string }) =>
        Promise.resolve({ card_id, ...faces('<p>Q</p>', '<p>A</p>'), edit_href: '' }),
      ),
      getExtraNew: vi.fn().mockRejectedValue(new Error('none')),
      submitSelfReview,
      undoReview,
      buryReview,
    };
    const target = document.createElement('div');
    document.body.appendChild(target);
    instance = mount(ReviewView, { target, props: { client: client as unknown as ApiClient } });
    await flush();
    const shown = () => target.querySelector('[data-testid="review-card"]')?.getAttribute('data-card-id') ?? null;
    const button = (id: string) => target.querySelector(`[data-testid="${id}"]`) as HTMLButtonElement;
    const press = async (key: string) => {
      window.dispatchEvent(new KeyboardEvent('keydown', { key, bubbles: true }));
      await flush();
    };
    const click = async (id: string) => {
      button(id).click();
      await flush();
    };
    return { target, client, shown, button, press, click };
  }

  const reply = (next: DueCard | null, size: number) => ({
    version: 1,
    cards: next ? [next] : [],
    queue_size: size,
    new_remaining: size,
  });

  it('moves between cards without sending any progress', async () => {
    const view = await setup(['a', 'b', 'c']);
    expect(view.shown()).toBe('a');
    expect(view.button('review-previous').disabled).toBe(true);

    await view.click('review-next');
    expect(view.shown()).toBe('b');
    await view.press('ArrowRight');
    expect(view.shown()).toBe('c');
    expect(view.button('review-next').disabled).toBe(true);
    await view.press('ArrowRight');
    expect(view.shown()).toBe('c');
    await view.press('ArrowLeft');
    await view.click('review-previous');
    expect(view.shown()).toBe('a');

    expect(view.client.submitSelfReview).not.toHaveBeenCalled();
    expect(view.client.buryReview).not.toHaveBeenCalled();
    expect(view.client.getDueCards).toHaveBeenCalledTimes(1);
  });

  it('shows the question side again after leaving a revealed card', async () => {
    const view = await setup(['a', 'b']);
    await view.press(' ');
    expect(view.button('review-reveal')).toBeNull();
    await view.press('ArrowRight');
    expect(view.button('review-reveal')).not.toBeNull();
  });

  it('goes on from the browsed card after a rating and returns to the skipped one at the end', async () => {
    const view = await setup(['a', 'b', 'c'], [reply(card('a'), 2), reply(card('a'), 1), reply(null, 0)]);
    await view.press('ArrowRight');
    await view.press(' ');
    await view.press('3');
    expect(view.client.submitSelfReview.mock.calls[0]?.[0]).toMatchObject({ card_id: 'b', rating: 3 });
    expect(view.shown()).toBe('c');
    await view.press(' ');
    await view.press('3');
    expect(view.shown()).toBe('a');
    await view.press(' ');
    await view.press('3');
    expect(view.shown()).toBeNull();
  });

  it('follows the server order while the learner has not browsed', async () => {
    const view = await setup(['a', 'b', 'c'], [reply(card('c'), 2)]);
    await view.press(' ');
    await view.press('3');
    expect(view.shown()).toBe('c');
    expect(view.button('review-previous').disabled).toBe(true);
    await view.press('ArrowRight');
    expect(view.shown()).toBe('b');
  });

  it('sends the fresh version of a card that came back while browsing', async () => {
    const view = await setup(['a', 'b'], [reply(card('a', 5), 2), reply(null, 0)]);
    await view.press('ArrowRight');
    await view.press('ArrowLeft');
    await view.press(' ');
    await view.press('1');
    expect(view.shown()).toBe('b');
    await view.press('ArrowRight');
    expect(view.shown()).toBe('a');
    await view.press(' ');
    await view.press('3');
    expect(view.client.submitSelfReview.mock.calls[1]?.[0]).toMatchObject({ card_id: 'a', expected_version: 5 });
  });

  it('puts an undone card back before the card on screen', async () => {
    const view = await setup(['a', 'b', 'c'], [reply(card('a'), 2)]);
    await view.press('ArrowRight');
    await view.press(' ');
    await view.press('3');
    view.client.undoReview.mockResolvedValueOnce({ ...reply(card('b', 2), 3), undone_card_id: 'b' });
    await view.press('u');
    expect(view.shown()).toBe('b');
    await view.press('ArrowRight');
    expect(view.shown()).toBe('c');
  });

  it('gives the focus back after a pointer click but keeps it for the keyboard', async () => {
    const view = await setup(['a', 'b', 'c']);
    const next = view.button('review-next');
    next.focus();
    next.dispatchEvent(new MouseEvent('click', { bubbles: true, detail: 1 }));
    await flush();
    expect(view.shown()).toBe('b');
    expect(document.activeElement).not.toBe(next);

    view.button('review-previous').focus();
    await view.click('review-previous');
    expect(view.shown()).toBe('a');
    expect(view.client.submitSelfReview).not.toHaveBeenCalled();
  });

  it('hides the arrows for a single card', async () => {
    const view = await setup(['a']);
    expect(view.button('review-next')).toBeNull();
    expect(view.button('review-previous')).toBeNull();
  });
});

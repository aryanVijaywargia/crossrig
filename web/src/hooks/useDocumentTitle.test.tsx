import { renderHook } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { useDocumentTitle } from './useDocumentTitle';

afterEach(() => {
  document.title = 'Crossrig';
});

describe('useDocumentTitle', () => {
  it('puts the page part before the app name', () => {
    renderHook(() => useDocumentTitle('Traces'));
    expect(document.title).toBe('Traces · Crossrig');
  });

  it('follows a changed title', () => {
    const { rerender } = renderHook(({ title }) => useDocumentTitle(title), {
      initialProps: { title: 'Trace' },
    });
    expect(document.title).toBe('Trace · Crossrig');

    rerender({ title: 'checkout-flow · Trace' });
    expect(document.title).toBe('checkout-flow · Trace · Crossrig');
  });

  it('puts back the app name on unmount', () => {
    const { unmount } = renderHook(() => useDocumentTitle('Settings'));
    expect(document.title).toBe('Settings · Crossrig');

    unmount();
    expect(document.title).toBe('Crossrig');
  });

  it('uses the app name alone when there is no page part', () => {
    document.title = 'Traces · Crossrig';
    renderHook(() => useDocumentTitle());
    expect(document.title).toBe('Crossrig');

    renderHook(() => useDocumentTitle(' \n\t '));
    expect(document.title).toBe('Crossrig');
  });

  it('collapses line breaks and tabs into single spaces', () => {
    renderHook(() => useDocumentTitle('  plan\n\nand\tact · Trace '));
    expect(document.title).toBe('plan and act · Trace · Crossrig');
  });
});

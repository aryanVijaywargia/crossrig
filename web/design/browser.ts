/** What the design needs from a browser that runs it in a closed frame. */

/** The theme is kept in localStorage, which can throw in a closed frame. */
export function keepStorageInMemory() {
  try {
    window.localStorage.setItem('crossrig_design', '1');
    window.localStorage.removeItem('crossrig_design');
  } catch {
    const values = new Map<string, string>();
    const storage: Pick<Storage, 'getItem' | 'setItem' | 'removeItem'> = {
      getItem: (key) => values.get(key) ?? null,
      setItem: (key, value) => void values.set(key, value),
      removeItem: (key) => void values.delete(key),
    };
    Object.defineProperty(window, 'localStorage', { value: storage, configurable: true });
  }
}

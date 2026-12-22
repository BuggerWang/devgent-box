/**
 * Lightweight bounded LRU cache backed by ES Map insertion order.
 * O(1) get/set with automatic oldest-entry eviction.
 */
export class LRUCache<K, V> {
  private readonly store = new Map<K, V>();
  private readonly maxSize: number;

  constructor(maxSize = 60) {
    this.maxSize = Math.max(1, maxSize);
  }

  get(key: K): V | undefined {
    const val = this.store.get(key);
    if (val === undefined) return undefined;
    // Refresh recency
    this.store.delete(key);
    this.store.set(key, val);
    return val;
  }

  set(key: K, value: V): void {
    this.store.delete(key);
    this.store.set(key, value);
    if (this.store.size > this.maxSize) {
      const oldest = this.store.keys().next().value;
      if (oldest !== undefined) {
        this.store.delete(oldest);
      }
    }
  }

  delete(key: K): boolean {
    return this.store.delete(key);
  }

  clear(): void {
    this.store.clear();
  }

  get size(): number {
    return this.store.size;
  }
}

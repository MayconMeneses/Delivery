// Fila persistente no aparelho (IndexedDB). Sobrevive a recarregar a página e a fechar o app.
import { type Command, MemoryStore, type Store } from './offlineQueue'

const DB = 'delivery-offline'
const STORE = 'commands'

function open(): Promise<IDBDatabase> {
  return new Promise((resolve, reject) => {
    const req = indexedDB.open(DB, 1)
    req.onupgradeneeded = () => req.result.createObjectStore(STORE, { keyPath: 'id' })
    req.onsuccess = () => resolve(req.result)
    req.onerror = () => reject(req.error)
  })
}

function run<T>(db: IDBDatabase, mode: IDBTransactionMode, fn: (s: IDBObjectStore) => IDBRequest<T>): Promise<T> {
  return new Promise((resolve, reject) => {
    const tx = db.transaction(STORE, mode)
    const req = fn(tx.objectStore(STORE))
    tx.oncomplete = () => resolve(req.result)
    tx.onerror = () => reject(tx.error)
    tx.onabort = () => reject(tx.error)
  })
}

class IdbStore implements Store {
  constructor(private db: Promise<IDBDatabase>) {}
  async all() { return run<Command[]>(await this.db, 'readonly', (s) => s.getAll() as IDBRequest<Command[]>) }
  async put(c: Command) { await run(await this.db, 'readwrite', (s) => s.put(c)) }
  async remove(id: string) { await run(await this.db, 'readwrite', (s) => s.delete(id)) }
}

/** IndexedDB quando existe; senão memória (a fila então não sobrevive a recarregar, e a tela avisa). */
export function deviceStore(): { store: Store; persistent: boolean } {
  if (typeof indexedDB === 'undefined') return { store: new MemoryStore(), persistent: false }
  return { store: new IdbStore(open()), persistent: true }
}

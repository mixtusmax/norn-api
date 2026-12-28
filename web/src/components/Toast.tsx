import { createContext, ReactNode, useCallback, useContext, useMemo, useRef, useState } from 'react';

export type ToastKind = 'success' | 'error' | 'info';

interface ToastRecord {
  id: number;
  kind: ToastKind;
  message: string;
}

interface ToastContextValue {
  notify: (kind: ToastKind, message: string, durationMs?: number) => void;
  success: (message: string, durationMs?: number) => void;
  error: (message: string, durationMs?: number) => void;
  info: (message: string, durationMs?: number) => void;
  dismiss: (id: number) => void;
}

const ToastContext = createContext<ToastContextValue | null>(null);

export function ToastProvider({ children }: { children: ReactNode }) {
  const [items, setItems] = useState<ToastRecord[]>([]);
  const seqRef = useRef(1);
  const timersRef = useRef<Map<number, number>>(new Map());

  const dismiss = useCallback((id: number) => {
    const timer = timersRef.current.get(id);
    if (timer !== undefined) {
      window.clearTimeout(timer);
      timersRef.current.delete(id);
    }
    setItems((prev) => prev.filter((item) => item.id !== id));
  }, []);

  const notify = useCallback(
    (kind: ToastKind, message: string, durationMs = 3800) => {
      const clean = (message || '').trim();
      if (!clean) return;
      const id = seqRef.current++;
      setItems((prev) => {
        const next = [...prev, { id, kind, message: clean }];
        if (next.length > 4) {
          const dropped = next.shift();
          if (dropped) {
            const oldTimer = timersRef.current.get(dropped.id);
            if (oldTimer !== undefined) {
              window.clearTimeout(oldTimer);
              timersRef.current.delete(dropped.id);
            }
          }
        }
        return next;
      });
      if (durationMs > 0) {
        const timer = window.setTimeout(() => {
          timersRef.current.delete(id);
          setItems((prev) => prev.filter((item) => item.id !== id));
        }, durationMs);
        timersRef.current.set(id, timer);
      }
    },
    [],
  );

  const success = useCallback((msg: string, ms?: number) => notify('success', msg, ms), [notify]);
  const error = useCallback((msg: string, ms?: number) => notify('error', msg, ms ?? 5200), [notify]);
  const info = useCallback((msg: string, ms?: number) => notify('info', msg, ms), [notify]);

  const value = useMemo<ToastContextValue>(
    () => ({ notify, success, error, info, dismiss }),
    [notify, success, error, info, dismiss],
  );

  return (
    <ToastContext.Provider value={value}>
      {children}
      {items.length > 0 && (
        <div className="toast-stack" aria-live="polite" aria-atomic="false">
          {items.map((item) => (
            <div
              key={item.id}
              className={`toast-item glass glass-thick toast-${item.kind}`}
              role={item.kind === 'error' ? 'alert' : 'status'}
            >
              <span className={`toast-dot toast-dot-${item.kind}`} aria-hidden="true" />
              <span className="toast-msg">{item.message}</span>
              <button
                type="button"
                className="toast-close"
                onClick={() => dismiss(item.id)}
                aria-label="Dismiss notification"
              >
                ×
              </button>
            </div>
          ))}
        </div>
      )}
    </ToastContext.Provider>
  );
}

export function useToast(): ToastContextValue {
  const ctx = useContext(ToastContext);
  if (!ctx) throw new Error('useToast must be used inside ToastProvider');
  return ctx;
}

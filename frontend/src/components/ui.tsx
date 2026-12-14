import { AlertCircle, ArrowLeft, ChevronLeft, ChevronRight, ImageOff, Inbox, LoaderCircle } from 'lucide-react';
import { cloneElement, useId, useState } from 'react';
import type { ReactElement, ReactNode } from 'react';
import { Link } from 'react-router-dom';
import { describeError, needsNewCsrf } from '../api/client';

const labels: Record<string, string> = {
  DRAFT: 'Черновик', ON_AUCTION: 'На аукционе', SOLD: 'Продан', UNSOLD: 'Не продан',
  SCHEDULED: 'Скоро', ACTIVE: 'Активен', FINISHED: 'Завершён', NO_BIDS: 'Без ставок',
  PENDING: 'Ожидает внесения', PAID: 'Оплачен', REFUNDED: 'Возвращён', FORFEITED: 'Удержан',
  AWAITING_PAYMENT: 'Ожидает оплаты', SHIPPED: 'Отправлена', RECEIVED: 'Получена',
  CLOSED: 'Закрыта', BLOCKED: 'Заблокирован',
};

export function Badge({ status, label }: { status: string; label?: string }) {
  return <span className={`badge badge--${status.toLowerCase()}`}>{label ?? labels[status] ?? status}</span>;
}

export function Empty({ title, text, children, loading = false }: {
  title: string; text?: string; children?: ReactNode; loading?: boolean;
}) {
  const Icon = loading ? LoaderCircle : Inbox;
  return <div className="empty" role={loading ? 'status' : undefined}>
    <div className="empty-icon"><Icon className={loading ? 'animate-spin' : ''} aria-hidden="true" size={23} /></div>
    <h3>{title}</h3>
    {text && <p>{text}</p>}
    {children}
  </div>;
}

export function QueryFailure({ error, retry }: { error: unknown; retry?: () => unknown }) {
  return <div className="empty">
    <div className="empty-icon"><AlertCircle aria-hidden="true" size={23} /></div>
    <h3>Данные недоступны</h3><p role="alert">{describeError(error)}</p>
    {retry && <button className="button button-outline" onClick={retry}>Повторить запрос</button>}
  </div>;
}

export function Feedback({ error, success }: { error?: unknown; success?: string }) {
  if (error) return <p className="feedback feedback-error" role="alert">
    {describeError(error)}{' '}{needsNewCsrf(error) && <Link className="text-link" to="/login?reauth=1">Войти заново</Link>}
  </p>;
  return success ? <p className="feedback feedback-success" role="status">{success}</p> : null;
}

export function Field({ label, children, error, hint }: {
  label: string;
  children: ReactElement<{ id?: string; 'aria-invalid'?: boolean; 'aria-describedby'?: string }>;
  error?: string;
  hint?: string;
}) {
  const id = useId();
  const descriptionId = `${id}-description`;
  return <div className="field">
    <label htmlFor={id}>{label}</label>
    {cloneElement(children, {
      id,
      'aria-invalid': error ? true : undefined,
      'aria-describedby': error || hint ? descriptionId : undefined,
    })}
    {error ? <small className="field-error" id={descriptionId} role="alert">{error}</small> :
      hint && <small id={descriptionId}>{hint}</small>}
  </div>;
}

export function PageTitle({ title, text, back, action }: {
  title: string; text?: string; back?: { to: string; label: string }; action?: ReactNode;
}) {
  return <header className="page-title">
    {back && <Link className="back-link" to={back.to}><ArrowLeft size={17} />{back.label}</Link>}
    <div className="title-row"><div><h1>{title}</h1>{text && <p>{text}</p>}</div>{action}</div>
  </header>;
}

export function Pagination({ page, hasNext, change }: {
  page: number; hasNext: boolean; change: (page: number) => void;
}) {
  if (!page && !hasNext) return null;
  return <nav className="pagination" aria-label="Страницы">
    <button className="button button-outline icon-button" type="button" disabled={!page}
      onClick={() => change(page - 1)} aria-label="Предыдущая страница"><ChevronLeft size={19} /></button>
    <span>Страница {page + 1}</span>
    <button className="button button-outline icon-button" type="button" disabled={!hasNext}
      onClick={() => change(page + 1)} aria-label="Следующая страница"><ChevronRight size={19} /></button>
  </nav>;
}

export function LotImage({ src, alt, lazy = true }: { src?: string; alt: string; lazy?: boolean }) {
  const [failedSrc, setFailedSrc] = useState<string>();
  if (src && src !== failedSrc) {
    return <img src={src} alt={alt} loading={lazy ? 'lazy' : 'eager'} onError={() => setFailedSrc(src)} />;
  }
  return <div className="image-placeholder"><ImageOff size={28} aria-hidden="true" /><span>Без фотографии</span></div>;
}

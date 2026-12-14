import type { AuctionSummary } from '../api/types';

export const MAX_KOPECKS = 1_000_000_000_000;
const rubles = new Intl.NumberFormat('ru-RU', { style: 'currency', currency: 'RUB', minimumFractionDigits: 0 });
const dates = new Intl.DateTimeFormat('ru-RU', { dateStyle: 'medium', timeStyle: 'short' });
export const money = (kopecks: number) => rubles.format(kopecks / 100);
export const date = (value: string) => dates.format(new Date(value));

export function routeId(value?: string) {
  if (!value || !/^[1-9]\d*$/.test(value)) return 0;
  const id = Number(value);
  return Number.isSafeInteger(id) && id > 0 ? id : 0;
}

export function toKopecks(display: string) {
  const match = /^(\d+)(?:[.,](\d{1,2}))?$/.exec(display.trim());
  if (!match) return null;
  const amount = Number(match[1]) * 100 + Number((match[2] ?? '').padEnd(2, '0'));
  return Number.isSafeInteger(amount) && amount > 0 && amount <= MAX_KOPECKS ? amount : null;
}

export function minimumBid(auction: Pick<AuctionSummary, 'leader_id' | 'start_price' | 'current_price' | 'min_step'>) {
  return auction.leader_id === null ? auction.start_price : auction.current_price + auction.min_step;
}

export function countdown(ms: number) {
  const total = Math.max(0, Math.ceil(ms / 1000));
  const days = Math.floor(total / 86_400);
  const parts = [Math.floor(total / 3600) % 24, Math.floor(total / 60) % 60, total % 60];
  return `${days ? `${days} д · ` : ''}${parts.map((n) => String(n).padStart(2, '0')).join(':')}`;
}

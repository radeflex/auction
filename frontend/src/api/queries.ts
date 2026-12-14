import type { QueryClient } from '@tanstack/react-query';

export const accountPageSize = 12;

export const keys = {
  me: ['me'] as const,
  topics: ['topics'] as const,
  lots: ['lots'] as const,
  lot: (id: number, user?: number) => ['lot', id, user ?? 0] as const,
  auctions: ['auction'] as const,
  auction: (id: number) => ['auction', id] as const,
  private: ['private'] as const,
  myLots: ['private', 'lots'] as const,
  deposits: ['private', 'deposits'] as const,
  subscriptions: ['private', 'subscriptions'] as const,
  notices: ['private', 'notices'] as const,
  deals: ['private', 'deals'] as const,
  deal: (user: number, id: number) => ['private', 'deals', user, 'detail', id] as const,
  autobid: (user: number, id: number) => ['private', 'autobid', user, id] as const,
};

export function refreshLot(client: QueryClient, id: number) {
  return Promise.all([
    client.invalidateQueries({ queryKey: ['lot', id] }),
    client.invalidateQueries({ queryKey: keys.lots }),
    client.invalidateQueries({ queryKey: keys.myLots }),
  ]);
}

export function refreshPayments(client: QueryClient) {
  return Promise.all([
    client.invalidateQueries({ queryKey: keys.deposits }),
    client.invalidateQueries({ queryKey: keys.deals }),
  ]);
}

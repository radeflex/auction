import { http, httpStatus } from './client';
import type {
  Auction, AuctionInput, Autobid, AutobidInput, BidResult, Credentials, Deal, Deposit, Lot, LotInput,
  Notice, PageParams, Payment, Photo, ProfileUpdate, Session, Subscriptions, Topic, User,
} from './types';

const get = <T>(url: string, signal?: AbortSignal, params?: object) =>
  http.get<T>(url, { signal, params }).then(({ data }) => data);
const post = <T = void>(url: string, body?: object) => http.post<T>(url, body).then(({ data }) => data);
const patch = <T = void>(url: string, body?: object) => http.patch<T>(url, body).then(({ data }) => data);
const put = <T = void>(url: string, body: object) => http.put<T>(url, body).then(({ data }) => data);
const remove = (url: string) => http.delete<void>(url).then(() => undefined);

export const api = {
  me: async (signal?: AbortSignal) => {
    try {
      return await get<User>('/api/users/me', signal);
    } catch (error) {
      if ([401, 403].includes(httpStatus(error) ?? 0)) return null;
      throw error;
    }
  },
  login: (body: Credentials) => post<Session>('/api/auth/login', body),
  register: (body: Credentials & { email: string }) => post<Session>('/api/auth/register', body),
  logout: () => post('/api/auth/logout'),
  updateMe: (body: ProfileUpdate) => patch<User>('/api/users/me', body),
  blockUser: ({ id, status }: { id: number; status: User['status'] }) => patch(`/api/admin/users/${id}`, { status }),

  topics: (signal?: AbortSignal) => get<Topic[]>('/api/topics', signal),
  createTopic: (name: string) => post<Topic>('/api/topics', { name }),
  lots: (params: PageParams & { q?: string; topic?: number }, signal?: AbortSignal) =>
    get<Lot[]>('/api/lots', signal, params),
  lot: (id: number, signal?: AbortSignal) => get<Lot>(`/api/lots/${id}`, signal),
  myLots: (params: PageParams, signal?: AbortSignal) => get<Lot[]>('/api/users/me/lots', signal, params),
  createLot: (body: LotInput) => post<{ id: number; status: 'DRAFT' }>('/api/lots', body),
  updateLot: (id: number, body: LotInput) => patch(`/api/lots/${id}`, body),
  uploadPhoto: ({ lot, photo, file, main, position }: {
    lot: number; photo?: number; file: File; main: boolean; position: number;
  }) => {
    const body = new FormData();
    body.set('file', file);
    body.set('is_main', String(main));
    body.set('position', String(position));
    return photo === undefined
      ? post<Photo>(`/api/lots/${lot}/photos`, body)
      : put<Photo>(`/api/lots/${lot}/photos/${photo}`, body);
  },
  deletePhoto: (lot: number, photo: number) => remove(`/api/lots/${lot}/photos/${photo}`),
  createAuction: (lot: number, body: AuctionInput) =>
    post<{ id: number; status: 'SCHEDULED' }>(`/api/lots/${lot}/auctions`, body),

  auction: (id: number, params: PageParams, signal?: AbortSignal) =>
    get<Auction>(`/api/auctions/${id}`, signal, params),
  participate: (id: number) => post<{ participation_id: number; deposit_id: number; payment: Payment }>(
    `/api/auctions/${id}/participations`,
  ),
  bid: (id: number, amount: number) => post<BidResult>(`/api/auctions/${id}/bids`, { amount }),
  autobid: async (id: number, signal?: AbortSignal) => {
    try {
      return await get<Autobid>(`/api/auctions/${id}/autobid`, signal);
    } catch (error) {
      if (httpStatus(error) === 404) return null;
      throw error;
    }
  },
  createAutobid: (id: number, body: AutobidInput) => put<Pick<Autobid, 'id' | 'initial_amount' | 'max_amount'>>(
    `/api/auctions/${id}/autobid`, body,
  ),

  subscriptions: (signal?: AbortSignal) => get<Subscriptions>('/api/subscriptions', signal),
  subscribeTopic: (id: number, subscribed: boolean) => subscribed
    ? remove(`/api/subscriptions/topics/${id}`) : post(`/api/subscriptions/topics/${id}`),
  subscribeLot: (id: number) => post(`/api/subscriptions/lots/${id}`),
  notifications: (params: PageParams, signal?: AbortSignal) => get<Notice[]>('/api/notifications', signal, params),
  readNotice: (id: number) => patch(`/api/notifications/${id}`),
  deposits: (params: PageParams, signal?: AbortSignal) => get<Deposit[]>('/api/users/me/deposits', signal, params),
  async auctionDeposit(user: number, auction: number, signal?: AbortSignal) {
    const limit = 100;
    for (let offset = 0; ; offset += limit) {
      const deposits = await api.deposits({ limit, offset }, signal);
      const item = deposits.find((deposit) => deposit.auction_id === auction && deposit.user_id === user);
      if (item || deposits.length < limit) return item ?? null;
    }
  },
  confirmMockPayment: (id: string) =>
    post<{ status: 'confirmed'; mode: 'mock' }>(`/api/dev/payments/${encodeURIComponent(id)}/confirm`),

  deals: (params: PageParams, signal?: AbortSignal) => get<Deal[]>('/api/users/me/deals', signal, params),
  deal: (id: number, signal?: AbortSignal) => get<Deal>(`/api/deals/${id}`, signal),
  dealPayment: (id: number) => post<Payment>(`/api/deals/${id}/payment`),
  address: (id: number, address: string) => put(`/api/deals/${id}/address`, { address }),
  shipment: (id: number, status: 'SHIPPED' | 'RECEIVED', tracking_number: string) =>
    patch(`/api/deals/${id}/shipment`, { status, tracking_number }),
  closeDeal: (id: number, review: string) => post(`/api/deals/${id}/close`, { review }),
};

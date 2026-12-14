import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { ArrowUpRight, Plus } from 'lucide-react';
import { Link } from 'react-router-dom';
import { accountPageSize, keys } from '../../api/queries';
import { api } from '../../api/services';
import type { Notice, PageParams } from '../../api/types';
import { LotCard } from '../../components/LotCard';
import { Badge, Empty, Feedback, Pagination, QueryFailure } from '../../components/ui';
import { useSession } from '../../features/session/useSession';
import { SubscriptionButton } from '../../features/subscriptions/SubscriptionButton';
import { date, money } from '../../utils/format';

function useAccountPage<T>(prefix: readonly string[], load: (params: PageParams, signal?: AbortSignal) => Promise<T[]>,
  interval?: number) {
  const [page, change] = useState(0);
  const { data: user } = useSession();
  const query = useQuery({
    queryKey: [...prefix, user?.id, page],
    queryFn: ({ signal }) => load({ limit: accountPageSize, offset: page * accountPageSize }, signal),
    enabled: Boolean(user),
    refetchInterval: interval,
  });
  return { query, pagination: <Pagination page={page} hasNext={query.data?.length === accountPageSize} change={change} /> };
}

export function MyLots() {
  const { query, pagination } = useAccountPage(keys.myLots, api.myLots, 30_000);
  return <section className="stack">
    <div className="title-row"><h2>Мои лоты</h2><Link className="button" to="/lots/new"><Plus size={17} /> Создать лот</Link></div>
    {query.isPending ? <Empty loading title="Загружаем лоты…" /> :
      query.isError ? <QueryFailure error={query.error} retry={query.refetch} /> :
        query.data.length ? <div className="lot-grid account-lots">
          {query.data.map((lot) => <LotCard key={lot.id} lot={lot} />)}
        </div> : <Empty title="На этой странице нет лотов" text="Создайте лот, чтобы выставить его на торги." />}
    {pagination}
  </section>;
}

export function Deposits() {
  const { data: user } = useSession();
  const { query, pagination } = useAccountPage(keys.deposits, api.deposits, 15_000);
  return <section className="stack">
    <header><h2>{user?.role === 'ADMIN' ? 'Залоги участников' : 'Мои залоги'}</h2><p className="muted">Внесение и возврат залогов по аукционам.</p></header>
    {query.isPending ? <Empty loading title="Загружаем залоги…" /> :
      query.isError ? <QueryFailure error={query.error} retry={query.refetch} /> :
        query.data.length ? <ul className="data-list">{query.data.map((item) => <li key={item.id}>
          <div><Link className="text-link" to={`/auctions/${item.auction_id}`}>Аукцион №{item.auction_id} <ArrowUpRight size={14} /></Link>
            <small>{date(item.created_at)}{user?.role === 'ADMIN' && ` · пользователь №${item.user_id}`}</small></div>
          <div><strong>{money(item.amount)}</strong><Badge status={item.status} label={item.status === 'PAID' ? 'Внесён' : undefined} /></div>
        </li>)}</ul> : <Empty title="Залогов на этой странице нет" text="Залог появляется после регистрации на аукцион." />}
    {pagination}
  </section>;
}

export function Deals() {
  const { data: user } = useSession();
  const { query, pagination } = useAccountPage(keys.deals, api.deals, 15_000);
  return <section className="stack">
    <header><h2>Мои сделки</h2><p className="muted">Покупки и продажи после завершения торгов.</p></header>
    {query.isPending ? <Empty loading title="Загружаем сделки…" /> :
      query.isError ? <QueryFailure error={query.error} retry={query.refetch} /> :
        query.data.length ? <ul className="data-list">{query.data.map((item) => <li key={item.id}>
          <div><Link className="text-link" to={`/account/deals/${item.id}`}>{item.title} <ArrowUpRight size={15} /></Link>
            <small>{user?.id === item.buyer_id ? 'Покупка' : 'Продажа'} · сделка №{item.id}</small></div>
          <div><strong>{money(item.amount)}</strong><Badge status={item.status} label={item.status === 'PAID' ? 'Оплачена' : item.status === 'FORFEITED' ? 'Залог удержан' : undefined} /></div>
        </li>)}</ul> : <Empty title="Сделок на этой странице нет" text="Здесь появятся сделки по выигранным и проданным лотам." />}
    {pagination}
  </section>;
}

export function Subscriptions() {
  const { data: user } = useSession();
  const query = useQuery({
    queryKey: [...keys.subscriptions, user?.id],
    queryFn: ({ signal }) => api.subscriptions(signal),
    enabled: Boolean(user),
  });
  const topics = useQuery({ queryKey: keys.topics, queryFn: ({ signal }) => api.topics(signal) });
  return <section className="stack">
    <header><h2>Подписки</h2><p className="muted">Тематики и лоты, за которыми вы следите.</p></header>
    {query.isPending ? <Empty loading title="Загружаем подписки…" /> :
      query.isError ? <QueryFailure error={query.error} retry={query.refetch} /> : <>
        <section className="panel stack"><h3>Тематики</h3>
          {topics.isError && <QueryFailure error={topics.error} retry={topics.refetch} />}
          {topics.isPending && <p className="muted">Загружаем тематики…</p>}
          {topics.data?.length === 0 && <p className="muted">Тематик пока нет.</p>}
          {(topics.data ?? query.data.topics).map((topic) => <div className="title-row subscription-row" key={topic.id}>
            <Link className="text-link" to={`/?topic=${topic.id}#catalog`}>{topic.name}</Link>
            <SubscriptionButton type="topic" id={topic.id} />
          </div>)}
        </section>
        <section className="panel stack"><h3>Лоты</h3>
          {query.data.lots.length ? <ul className="data-list">{query.data.lots.map((lot) => <li key={lot.id}>
            <Link className="text-link" to={`/lots/${lot.id}`}>{lot.title} <ArrowUpRight size={15} /></Link><Badge status={lot.status} />
          </li>)}</ul> : <p className="muted">Подписок на лоты пока нет.</p>}
        </section>
      </>}
  </section>;
}

const noticeTitles: Record<string, string> = {
  LOT_PUBLISHED: 'Новый лот в вашей тематике', AUCTION_STARTED: 'Аукцион начался',
  BID_PLACED: 'Новая ставка', END_TIME_EXTENDED: 'Торги продлены',
  AUCTION_FINISHED: 'Аукцион завершился', DEAL_PAID: 'Сделка оплачена',
  DEAL_SHIPPED: 'Лот отправлен', DEAL_RECEIVED: 'Лот получен', DEAL_FORFEITED: 'Срок оплаты сделки истёк',
};

function Notification({ notice }: { notice: Notice }) {
  const client = useQueryClient();
  const read = useMutation({
    mutationFn: () => api.readNotice(notice.id),
    onSuccess: () => client.invalidateQueries({ queryKey: keys.notices }),
  });
  const target = notice.payload.deal_id ? `/account/deals/${notice.payload.deal_id}` :
    notice.payload.auction_id ? `/auctions/${notice.payload.auction_id}` :
      notice.payload.lot_id ? `/lots/${notice.payload.lot_id}` : null;
  const message = notice.event_type === 'BID_PLACED' && notice.payload.amount !== undefined ? money(notice.payload.amount) :
    notice.event_type === 'END_TIME_EXTENDED' && notice.payload.ends_at ? `Новое окончание: ${date(notice.payload.ends_at)}` : undefined;
  return <li className={notice.read_at ? '' : 'notice-unread'}>
    <div><strong>{noticeTitles[notice.event_type] ?? 'Уведомление об аукционе'}{!notice.read_at && <span className="unread-dot" aria-label="Непрочитанное" />}</strong>
      <small>{date(notice.created_at)}{message && ` · ${message}`}</small>
      <Feedback error={read.error} />
    </div>
    <div className="notice-actions">
      {target && <Link className="text-link" to={target}>Открыть <ArrowUpRight size={14} /></Link>}
      {!notice.read_at && <button className="button button-outline" disabled={read.isPending} onClick={() => read.mutate()}>Отметить прочитанным</button>}
    </div>
  </li>;
}

export function Notifications() {
  const { query, pagination } = useAccountPage(keys.notices, api.notifications, 30_000);
  return <section className="stack">
    <header><h2>Уведомления</h2><p className="muted">События торгов, подписок и сделок.</p></header>
    {query.isPending ? <Empty loading title="Загружаем уведомления…" /> :
      query.isError ? <QueryFailure error={query.error} retry={query.refetch} /> :
        query.data.length ? <ul className="data-list notices">{query.data.map((notice) => <Notification key={notice.id} notice={notice} />)}</ul> :
          <Empty title="Уведомлений на этой странице нет" text="Подпишитесь на лоты и тематики, чтобы получать обновления." />}
    {pagination}
  </section>;
}

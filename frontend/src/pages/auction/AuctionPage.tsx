import { useEffect, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { ArrowRight, Clock3, Radio } from 'lucide-react';
import { Link, useParams } from 'react-router-dom';
import { api } from '../../api/services';
import { keys } from '../../api/queries';
import type { Auction } from '../../api/types';
import { Badge, Empty, LotImage, PageTitle, Pagination, QueryFailure } from '../../components/ui';
import { useSocket } from '../../features/realtime/useSocket';
import { useSession } from '../../features/session/useSession';
import { countdown, date, minimumBid, money, routeId } from '../../utils/format';
import { TradingActions } from './TradingActions';

const bidLimit = 12;

function History({ auction }: { auction: Auction }) {
  const [page, change] = useState(0);
  const history = useQuery({
    queryKey: [...keys.auction(auction.id), page * bidLimit],
    queryFn: ({ signal }) => api.auction(auction.id, { limit: bidLimit, offset: page * bidLimit }, signal),
    enabled: page !== 0,
  });
  const bids = page ? history.data?.bids : auction.bids;
  return <section className="panel bid-history">
    <h2>История ставок</h2>
    {page !== 0 && history.isError ? <QueryFailure error={history.error} retry={history.refetch} /> :
      !bids ? <Empty loading title="Загружаем ставки…" /> :
        bids.length === 0 ? <Empty title={page ? 'Ставок на этой странице нет' : 'Ставок пока нет'} /> :
          <ol className="bid-list">
            {bids.map((bid) => <li key={bid.id}>
              <div><strong>{bid.login}</strong><small>{date(bid.created_at)}</small></div>
              <div><strong>{money(bid.amount)}</strong><small>{bid.method === 'AUTO' ? 'Автоматическая' : 'Ручная'}</small></div>
            </li>)}
          </ol>}
    <Pagination page={page} hasNext={bids?.length === bidLimit} change={change} />
  </section>;
}

export function AuctionPage() {
  const id = routeId(useParams().id);
  const { data: user } = useSession();
  const query = useQuery({
    queryKey: [...keys.auction(id), 0],
    queryFn: ({ signal }) => api.auction(id, { limit: bidLimit, offset: 0 }, signal),
    enabled: Boolean(id),
    refetchInterval: (current) => {
      const status = current.state.data?.status;
      return status === 'ACTIVE' || status === 'SCHEDULED' ? 8_000 : false;
    },
  });
  const auction = query.data;
  const running = auction?.status === 'ACTIVE' || auction?.status === 'SCHEDULED';
  const live = useSocket(running ? `/ws/auctions/${id}` : null, id || undefined);
  const lot = useQuery({
    queryKey: keys.lot(auction?.lot_id ?? 0, user?.id),
    queryFn: ({ signal }) => api.lot(auction!.lot_id, signal),
    enabled: Boolean(auction),
  });
  const [clock, setClock] = useState(Date.now);
  useEffect(() => {
    const timer = window.setInterval(() => setClock(Date.now()), 1_000);
    return () => window.clearInterval(timer);
  }, []);

  const now = auction ? Date.parse(auction.server_time) + Math.max(0, clock - query.dataUpdatedAt) : clock;
  const start = Date.parse(auction?.starts_at ?? '');
  const end = Date.parse(auction?.ends_at ?? '');
  const atBoundary = auction?.status === 'ACTIVE' && now >= end ||
    auction?.status === 'SCHEDULED' && now >= start;
  const refetch = query.refetch;
  useEffect(() => {
    if (!atBoundary) return;
    void refetch();
    const timer = window.setInterval(() => void refetch(), 4_000);
    return () => window.clearInterval(timer);
  }, [atBoundary, refetch]);

  if (!id) return <Empty title="Проверьте адрес аукциона" />;
  if (query.isPending) return <Empty loading title="Загружаем торги…" />;
  if (!auction) return <QueryFailure error={query.error} retry={query.refetch} />;

  const item = lot.data;
  const photo = item?.photos.find((value) => value.is_main) ?? item?.photos[0];
  const winner = auction.bids.find((bid) => bid.user_id === auction.leader_id)?.login;
  return <>
    <PageTitle title={item?.title ?? `Аукцион №${id}`}
      back={{ to: `/lots/${auction.lot_id}`, label: 'Карточка лота' }}
      action={running && <span className={`connection ${live ? 'connection-live' : ''}`}><Radio size={17} />
        {live ? 'Прямой эфир' : 'Обновление по запросу'}</span>} />
    {query.isError && <QueryFailure error={query.error} retry={query.refetch} />}
    <div className="detail-grid auction-grid" key={id}>
      <div className="stack">
        <div className="gallery-main auction-photo"><LotImage src={photo?.url} alt={item?.title ?? 'Лот'} lazy={false} /></div>
        <History auction={auction} />
      </div>
      <div className="stack">
        <section className="panel auction-summary">
          <Badge status={auction.status} />
          <div className="current-price">
            <p>{auction.status === 'FINISHED' ? 'Итоговая цена' : auction.leader_id === null ? 'Начальная цена' : 'Текущая цена'}</p>
            <strong>{money(auction.leader_id === null ? auction.start_price : auction.current_price)}</strong>
          </div>
          {running ? <>
            <div className="timer"><Clock3 size={21} /><div>
              <span>{auction.status === 'SCHEDULED' ? 'До начала' : 'До окончания'}</span>
              <strong>{countdown((auction.status === 'SCHEDULED' ? start : end) - now)}</strong>
            </div></div>
            {atBoundary && <p className="muted" role="status">Уточняем статус торгов…</p>}
            <dl className="facts">
              <div><dt>Минимальный шаг</dt><dd>{money(auction.min_step)}</dd></div>
              <div><dt>Следующая ставка от</dt><dd>{money(minimumBid(auction))}</dd></div>
              <div><dt>Залог</dt><dd>{money(auction.deposit_amount)}</dd></div>
              <div><dt>Окончание</dt><dd>{date(auction.ends_at)}</dd></div>
            </dl>
          </> : <div className="auction-result">
            <h2>Результат торгов</h2>
            <p>{auction.status === 'NO_BIDS' ? 'Аукцион завершился без ставок.' : `Победитель: ${winner ?? `участник №${auction.leader_id}`}`}</p>
            {user && (user.id === auction.leader_id || user.id === item?.seller_id) &&
              <Link className="button button-outline" to="/account/deals">Мои сделки <ArrowRight size={17} /></Link>}
          </div>}
        </section>
        {running && (lot.isError ? <QueryFailure error={lot.error} retry={lot.refetch} /> : item ?
          <TradingActions auction={auction} seller={item.seller_id} ended={now >= end} /> :
          <Empty loading title="Проверяем доступ к лоту…" />)}
      </div>
    </div>
  </>;
}

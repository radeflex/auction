import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { ArrowUpRight, Pencil } from 'lucide-react';
import { Link, useParams } from 'react-router-dom';
import { keys } from '../../api/queries';
import { api } from '../../api/services';
import type { Lot } from '../../api/types';
import { Badge, Empty, LotImage, PageTitle, QueryFailure } from '../../components/ui';
import { SubscriptionButton } from '../../features/subscriptions/SubscriptionButton';
import { useSession } from '../../features/session/useSession';
import { date, money, routeId } from '../../utils/format';

export function canEdit(lot: Lot) {
  return lot.status === 'DRAFT' || (lot.auction?.status === 'SCHEDULED' && Date.parse(lot.auction.starts_at) > Date.now());
}

function Gallery({ lot }: { lot: Lot }) {
  const [selection, select] = useState<number>();
  const photo = lot.photos.find((item) => item.id === selection) ?? lot.photos.find((item) => item.is_main) ?? lot.photos[0];
  return <div className="gallery">
    <div className="gallery-main"><LotImage src={photo?.url} alt={lot.title} lazy={false} /></div>
    {lot.photos.length > 1 && <div className="thumbnails" aria-label="Фотографии лота">
      {lot.photos.map((item, index) => <button key={item.id} aria-pressed={item.id === photo.id}
        aria-label={`Фотография ${index + 1}`} onClick={() => select(item.id)}>
        <LotImage src={item.url} alt="" />
      </button>)}
    </div>}
  </div>;
}

export function LotDetail() {
  const id = routeId(useParams().id);
  const { data: user } = useSession();
  const lot = useQuery({
    queryKey: keys.lot(id, user?.id),
    queryFn: ({ signal }) => api.lot(id, signal),
    enabled: Boolean(id),
    refetchInterval: (query) => query.state.data?.status === 'ON_AUCTION' ? 12_000 : false,
  });
  const topics = useQuery({ queryKey: keys.topics, queryFn: ({ signal }) => api.topics(signal) });
  if (!id) return <Empty title="Проверьте адрес лота" />;
  if (lot.isPending) return <Empty loading title="Загружаем лот…" />;
  if (lot.isError) return <QueryFailure error={lot.error} retry={lot.refetch} />;

  const item = lot.data;
  const owner = item.seller_id === user?.id;
  const auction = item.auction;
  const canManage = owner && (canEdit(item) || item.status === 'UNSOLD');
  return <>
    <PageTitle title={item.title} back={{ to: '/#catalog', label: 'Каталог лотов' }}
      action={canManage && <Link className="button button-outline" to={`/lots/${id}/edit`}><Pencil size={17} /> Управление лотом</Link>} />
    <div className="detail-grid">
      <Gallery key={id} lot={item} />
      <section className="panel detail-copy">
        <div className="button-row"><Badge status={item.status} />{auction && <Badge status={auction.status} />}</div>
        <p className="eyebrow">{topics.data?.find((topic) => topic.id === item.topic_id)?.name ?? `Тематика №${item.topic_id}`}</p>
        <h2>О лоте</h2>
        <p className="preserve">{item.description}</p>
        {auction && <>
          <dl className="facts">
            <div><dt>{auction.leader_id === null ? 'Начальная цена' : auction.status === 'FINISHED' ? 'Итоговая цена' : 'Текущая цена'}</dt>
              <dd>{money(auction.leader_id === null ? auction.start_price : auction.current_price)}</dd></div>
            <div><dt>Шаг ставки</dt><dd>{money(auction.min_step)}</dd></div>
            <div><dt>Залог</dt><dd>{money(auction.deposit_amount)}</dd></div>
            <div><dt>Начало</dt><dd>{date(auction.starts_at)}</dd></div>
            <div><dt>Окончание</dt><dd>{date(auction.ends_at)}</dd></div>
          </dl>
          <Link className="button" to={`/auctions/${auction.id}`}>
            {auction.status === 'FINISHED' || auction.status === 'NO_BIDS' ? 'Посмотреть результаты' : 'Открыть торги'} <ArrowUpRight size={17} />
          </Link>
        </>}
        {item.status !== 'DRAFT' && <SubscriptionButton key={id} type="lot" id={id} />}
        {!auction && <p className="muted">Торги по этому лоту ещё не назначены.</p>}
      </section>
    </div>
  </>;
}

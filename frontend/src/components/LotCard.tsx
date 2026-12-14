import { ArrowUpRight, Clock3 } from 'lucide-react';
import { Link } from 'react-router-dom';
import type { Lot } from '../api/types';
import { date, money } from '../utils/format';
import { Badge, LotImage } from './ui';

export function LotCard({ lot, topic }: { lot: Lot; topic?: string }) {
  const photo = lot.photos.find((item) => item.is_main) ?? lot.photos[0];
  const auction = lot.auction;
  const hasBids = auction && auction.leader_id !== null;
  return <article className="lot-card">
    <Link className="card-link" to={`/lots/${lot.id}`} aria-label={lot.title}>
      <div className="lot-photo">
        <LotImage src={photo?.url} alt={lot.title} />
        <Badge status={auction && lot.status === 'ON_AUCTION' ? auction.status : lot.status} />
      </div>
      <div className="lot-card-copy">
        {topic && <p className="eyebrow">{topic}</p>}
        <h3>{lot.title}</h3>
        {auction && <>
          <span className="lot-price-caption">{hasBids ? (auction.status === 'FINISHED' ? 'Итоговая цена' : 'Текущая цена') : 'Начальная цена'}</span>
          <strong className="lot-price">{money(hasBids ? auction.current_price : auction.start_price)}</strong>
          {(auction.status === 'ACTIVE' || auction.status === 'SCHEDULED') && <p className="lot-time">
            <Clock3 size={15} />{auction.status === 'SCHEDULED' ? 'Начало' : 'Окончание'} {date(auction.status === 'SCHEDULED' ? auction.starts_at : auction.ends_at)}
          </p>}
        </>}
        <span className="card-arrow"><ArrowUpRight size={19} aria-hidden="true" /></span>
      </div>
    </Link>
  </article>;
}

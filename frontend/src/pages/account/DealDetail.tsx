import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Link, useParams } from 'react-router-dom';
import { keys, refreshPayments } from '../../api/queries';
import { api } from '../../api/services';
import type { Deal } from '../../api/types';
import { PaymentPanel } from '../../components/PaymentPanel';
import { Badge, Empty, Feedback, Field, PageTitle, QueryFailure } from '../../components/ui';
import { useSession } from '../../features/session/useSession';
import { date, money, routeId } from '../../utils/format';

function DealField({ heading, label, action, initial = '', min, max, multiline = false, save, success }: {
  heading: string; label: string; action: string; initial?: string; min?: number; max: number; multiline?: boolean;
  save: (value: string) => Promise<void>; success: string;
}) {
  const client = useQueryClient();
  const [error, setError] = useState('');
  const mutation = useMutation({ mutationFn: save, onSuccess: () => refreshPayments(client) });
  return <form className="panel form-stack" onSubmit={(event) => {
    event.preventDefault();
    const value = String(new FormData(event.currentTarget).get('value') ?? '').trim();
    const length = [...value].length;
    if (length < (min ?? 0) || length > max) {
      setError(min ? `От ${min} до ${max} символов.` : `До ${max} символов.`);
      return;
    }
    setError('');
    mutation.mutate(value);
  }}>
    <h3>{heading}</h3>
    <Field label={label} error={error}>
      {multiline ? <textarea name="value" rows={3} defaultValue={initial} required={Boolean(min)} /> :
        <input name="value" defaultValue={initial} required={Boolean(min)} />}
    </Field>
    <Feedback error={mutation.error} success={mutation.isSuccess ? success : undefined} />
    <button className="button" disabled={mutation.isPending}>{mutation.isPending ? 'Сохраняем…' : action}</button>
  </form>;
}

function DealPayment({ deal }: { deal: Deal }) {
  const payment = useMutation({ mutationFn: () => api.dealPayment(deal.id) });
  return <section className="panel form-stack">
    <h3>Оплата лота</h3>
    <p>Оплатите полную стоимость до {date(deal.payment_due_at)}.</p>
    <button className="button" disabled={payment.isPending} onClick={() => payment.mutate()}>
      {payment.isPending ? 'Получаем платёж…' : 'Перейти к оплате'}
    </button>
    <Feedback error={payment.error} />
    {payment.data && <PaymentPanel payment={payment.data} />}
  </section>;
}

export function DealDetail() {
  const id = routeId(useParams().id);
  const { data: user } = useSession();
  const query = useQuery({
    queryKey: keys.deal(user?.id ?? 0, id),
    queryFn: ({ signal }) => api.deal(id, signal),
    enabled: Boolean(id && user),
    refetchInterval: (state) => {
      const status = state.state.data?.status;
      return status === 'CLOSED' || status === 'FORFEITED' ? false : 8_000;
    },
  });
  const client = useQueryClient();
  const received = useMutation({
    mutationFn: (tracking: string) => api.shipment(id, 'RECEIVED', tracking),
    onSuccess: () => refreshPayments(client),
  });
  if (!id) return <Empty title="Проверьте адрес сделки" />;
  if (query.isPending) return <Empty loading title="Загружаем сделку…" />;
  if (query.isError) return <QueryFailure error={query.error} retry={query.refetch} />;
  const deal = query.data;
  const buyer = deal.buyer_id === user?.id;
  const seller = deal.seller_id === user?.id;
  return <section className="stack">
    <header className="title-row"><div><p className="eyebrow">Сделка №{id}</p><h2>{deal.title}</h2></div>
      <Link className="button button-outline" to={`/auctions/${deal.auction_id}`}>К результатам торгов</Link></header>
    <section className="panel form-stack">
      <div className="title-row"><strong className="lot-price">{money(deal.amount)}</strong>
        <Badge status={deal.status} label={deal.status === 'PAID' ? 'Оплачена' : deal.status === 'FORFEITED' ? 'Залог удержан' : undefined} /></div>
      <dl className="facts">
        <div><dt>Покупатель</dt><dd>{buyer ? 'Вы' : `№${deal.buyer_id}`}</dd></div>
        <div><dt>Продавец</dt><dd>{seller ? 'Вы' : `№${deal.seller_id}`}</dd></div>
        {deal.status === 'AWAITING_PAYMENT' && <div><dt>Срок оплаты</dt><dd>{date(deal.payment_due_at)}</dd></div>}
        {deal.paid_at && <div><dt>Дата оплаты</dt><dd>{date(deal.paid_at)}</dd></div>}
        {deal.address && <div><dt>Адрес доставки</dt><dd>{deal.address}</dd></div>}
        {deal.tracking_number && <div><dt>Трек-номер</dt><dd>{deal.tracking_number}</dd></div>}
        {deal.delivered_at && <div><dt>Дата получения</dt><dd>{date(deal.delivered_at)}</dd></div>}
        {deal.review && <div><dt>Отзыв</dt><dd>{deal.review}</dd></div>}
      </dl>
      {buyer && deal.status === 'SHIPPED' && <p className="muted">Подтвердите получение после доставки лота.</p>}
      {seller && deal.status === 'PAID' && !deal.address && <p className="muted">Покупатель ещё не указал адрес доставки.</p>}
      {seller && deal.status === 'AWAITING_PAYMENT' && <p className="muted">Ожидаем оплату от покупателя.</p>}
    </section>
    {buyer && deal.status === 'AWAITING_PAYMENT' && <DealPayment key={id} deal={deal} />}
    {buyer && deal.status === 'PAID' && <DealField key={`${id}-address`} heading="Доставка" label="Адрес доставки"
      action="Сохранить адрес" initial={deal.address ?? ''} min={5} max={100} multiline
      save={(value) => api.address(id, value)} success="Адрес сохранён." />}
    {seller && deal.status === 'PAID' && deal.address && <DealField key={`${id}-shipment`} heading="Отправка лота" label="Трек-номер (необязательно)"
      action="Отметить отправленным" max={100} save={(value) => api.shipment(id, 'SHIPPED', value)} success="Отправка подтверждена." />}
    {seller && deal.status === 'SHIPPED' && <section className="panel form-stack">
      <h3>Получение лота</h3>
      <button className="button button-outline" disabled={received.isPending}
        onClick={() => received.mutate(deal.tracking_number ?? '')}>Отметить доставленным</button>
      <Feedback error={received.error} />
    </section>}
    {buyer && (deal.status === 'SHIPPED' || deal.status === 'RECEIVED') && <DealField key={`${id}-receipt`} heading="Подтверждение получения"
      label="Отзыв (необязательно)" action="Подтвердить получение и закрыть сделку" max={255} multiline
      save={(value) => api.closeDeal(id, value)} success="Сделка закрыта." />}
  </section>;
}

export function AdminDeal() {
  return <>
    <PageTitle title="Просмотр сделки" back={{ to: '/admin', label: 'Администрирование' }} />
    <div className="content-narrow"><DealDetail /></div>
  </>;
}

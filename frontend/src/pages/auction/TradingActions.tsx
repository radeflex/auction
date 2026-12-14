import { zodResolver } from '@hookform/resolvers/zod';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useForm } from 'react-hook-form';
import { Link, useLocation } from 'react-router-dom';
import { z } from 'zod';
import { keys } from '../../api/queries';
import { api } from '../../api/services';
import type { Auction } from '../../api/types';
import { Badge, Feedback, Field, QueryFailure } from '../../components/ui';
import { PaymentPanel } from '../../components/PaymentPanel';
import { amount } from '../../features/forms/rules';
import { useSession } from '../../features/session/useSession';
import { MAX_KOPECKS, minimumBid, money, toKopecks } from '../../utils/format';

const bidSchema = z.object({ amount });
const autoSchema = z.object({ initial: amount, max: amount }).superRefine((values, context) => {
  const initial = toKopecks(values.initial);
  const max = toKopecks(values.max);
  if (initial !== null && max !== null && max < initial) {
    context.addIssue({ code: 'custom', path: ['max'], message: 'Лимит должен быть не ниже начальной ставки' });
  }
});
type ManualFields = z.infer<typeof bidSchema>;
type AutoFields = z.infer<typeof autoSchema>;

function ManualBid({ auction }: { auction: Auction }) {
  const client = useQueryClient();
  const form = useForm<ManualFields>({ resolver: zodResolver(bidSchema) });
  const bid = useMutation({
    mutationFn: (value: number) => api.bid(auction.id, value),
    onSuccess: () => form.reset(),
    onSettled: () => client.invalidateQueries({ queryKey: keys.auction(auction.id) }),
  });
  const minimum = minimumBid(auction);
  if (minimum > MAX_KOPECKS) return <p className="muted">Достигнут предел суммы ставок.</p>;
  return <form className="form-stack action-form" noValidate onSubmit={form.handleSubmit(({ amount: value }) => {
    const parsed = toKopecks(value)!;
    if (parsed < minimum) {
      form.setError('amount', { message: `Минимальная ставка ${money(minimum)}` });
      return;
    }
    bid.mutate(parsed);
  })}>
    <Field label="Ваша ставка, ₽" error={form.formState.errors.amount?.message} hint={`От ${money(minimum)}`}>
      <input inputMode="decimal" {...form.register('amount')} />
    </Field>
    <button className="button" disabled={bid.isPending}>{bid.isPending ? 'Отправляем…' : 'Сделать ставку'}</button>
    <Feedback error={bid.error} success={bid.isSuccess ? 'Ставка принята.' : undefined} />
  </form>;
}

function AutoBid({ auction, user, ended }: { auction: Auction; user: number; ended: boolean }) {
  const client = useQueryClient();
  const key = keys.autobid(user, auction.id);
  const query = useQuery({ queryKey: key, queryFn: ({ signal }) => api.autobid(auction.id, signal) });
  const form = useForm<AutoFields>({ resolver: zodResolver(autoSchema) });
  const create = useMutation({
    mutationFn: (value: AutoFields) => api.createAutobid(auction.id, {
      initial_amount: toKopecks(value.initial)!,
      max_amount: toKopecks(value.max)!,
    }),
    onSettled: () => Promise.all([
      client.invalidateQueries({ queryKey: key }),
      client.invalidateQueries({ queryKey: keys.auction(auction.id) }),
    ]),
  });
  if (query.isPending) return <p className="muted" role="status">Проверяем настройку автоставки…</p>;
  if (query.isError) return <QueryFailure error={query.error} retry={query.refetch} />;
  return <div className="stack action-form">
    <h3>Автоматическая ставка</h3>
    {query.data ? <>
      <dl className="facts">
        <div><dt>Начальная ставка</dt><dd>{money(query.data.initial_amount)}</dd></div>
        <div><dt>Ваш лимит</dt><dd>{money(query.data.max_amount)}</dd></div>
      </dl>
      <p className="muted">Автоставка уже настроена. Изменение и отмена недоступны.</p>
    </> : !ended && <form className="form-stack" noValidate onSubmit={form.handleSubmit((value) => {
      const initial = toKopecks(value.initial)!;
      const minimum = auction.status === 'ACTIVE' && auction.leader_id !== user ? minimumBid(auction) : auction.start_price;
      if (initial < minimum) {
        form.setError('initial', { message: `Начальная ставка от ${money(minimum)}` });
        return;
      }
      create.mutate(value);
    })}>
      <p className="muted">Система повышает ставку в пределах вашего лимита. Настройку можно сделать один раз.</p>
      <Field label="Начальная ставка, ₽" error={form.formState.errors.initial?.message}><input inputMode="decimal" {...form.register('initial')} /></Field>
      <Field label="Максимальная сумма, ₽" error={form.formState.errors.max?.message}><input inputMode="decimal" {...form.register('max')} /></Field>
      <button className="button button-outline" disabled={create.isPending || create.isSuccess}>
        {create.isPending ? 'Настраиваем…' : 'Настроить автоставку'}
      </button>
    </form>}
    <Feedback error={create.error} success={create.isSuccess ? 'Автоставка настроена.' : undefined} />
  </div>;
}

function Participation({ auction, user, ended }: { auction: Auction; user: number; ended: boolean }) {
  const client = useQueryClient();
  const deposit = useQuery({
    queryKey: [...keys.deposits, user, 'auction', auction.id],
    queryFn: ({ signal }) => api.auctionDeposit(user, auction.id, signal),
    refetchInterval: (query) => query.state.data?.status === 'PENDING' ? 8_000 : false,
  });
  const participation = useMutation({
    mutationFn: () => api.participate(auction.id),
    onSettled: () => Promise.all([
      client.invalidateQueries({ queryKey: keys.deposits }),
      client.invalidateQueries({ queryKey: keys.subscriptions }),
    ]),
  });
  return <section className="panel form-stack">
    <h2>Участие в аукционе</h2>
    {deposit.isPending ? <p className="muted" role="status">Проверяем залог…</p> :
      deposit.isError ? <QueryFailure error={deposit.error} retry={deposit.refetch} /> : <>
        {deposit.data && <div className="button-row"><span>Залог {money(deposit.data.amount)}</span>
          <Badge status={deposit.data.status} label={deposit.data.status === 'PAID' ? 'Внесён' : undefined} /></div>}
        {deposit.data?.status === 'PAID' ? <>
          {auction.status === 'ACTIVE' && !ended ? <ManualBid auction={auction} /> :
            <p className="muted">{ended ? 'Приём ставок завершён.' : 'Ручные ставки откроются после начала торгов.'}</p>}
          <AutoBid auction={auction} user={user} ended={ended} />
        </> : <>
          {!deposit.data && <p className="muted">Для участия внесите залог {money(auction.deposit_amount)}. Сумма возвращается проигравшим участникам и победителю после оплаты лота.</p>}
          {!ended && (!deposit.data || deposit.data.status === 'PENDING') &&
            <button className="button" disabled={participation.isPending} onClick={() => participation.mutate()}>
              {participation.isPending ? 'Получаем платёж…' :
                deposit.data ? 'Перейти к оплате залога' : 'Зарегистрироваться и внести залог'}
            </button>}
          {participation.data && !ended && <PaymentPanel payment={participation.data.payment} />}
          {ended && <p className="muted">Приём заявок и платежей по залогу завершён.</p>}
        </>}
      </>}
    <Feedback error={participation.error} />
    {deposit.data && <Link className="text-link" to="/account/deposits">История залогов</Link>}
  </section>;
}

export function TradingActions({ auction, seller, ended }: { auction: Auction; seller: number; ended: boolean }) {
  const session = useSession();
  const location = useLocation();
  if (session.isPending) return null;
  if (session.isError) return <QueryFailure error={session.error} retry={session.refetch} />;
  if (!session.data) return <section className="panel form-stack">
    <h2>Участие в аукционе</h2>
    <p>Войдите, чтобы зарегистрироваться и делать ставки.</p>
    <Link className="button" to="/login" state={{ from: location.pathname }}>Войти</Link>
  </section>;
  if (session.data.id === seller) return <section className="panel form-stack">
    <h2>Вы продавец этого лота</h2><p>Ставки могут делать зарегистрированные покупатели с внесённым залогом.</p>
    <Link className="text-link" to="/account/lots">Мои лоты</Link>
  </section>;
  return <Participation key={`${session.data.id}-${auction.id}`} auction={auction} user={session.data.id} ended={ended} />;
}

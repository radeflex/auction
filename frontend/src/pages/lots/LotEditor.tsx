import { zodResolver } from '@hookform/resolvers/zod';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';
import { useForm } from 'react-hook-form';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { z } from 'zod';
import { keys, refreshLot } from '../../api/queries';
import { api } from '../../api/services';
import type { Lot, Photo } from '../../api/types';
import { Badge, Empty, Feedback, Field, LotImage, PageTitle, QueryFailure } from '../../components/ui';
import { amount, identifier, text } from '../../features/forms/rules';
import { useSession } from '../../features/session/useSession';
import { routeId, toKopecks } from '../../utils/format';
import { canEdit } from './LotDetail';

const lotSchema = z.object({ title: text(1, 30), description: text(1, 255), topic_id: identifier });
type LotFields = z.infer<typeof lotSchema>;

function LotForm({ lot }: { lot?: Lot }) {
  const navigate = useNavigate();
  const client = useQueryClient();
  const topics = useQuery({ queryKey: keys.topics, queryFn: ({ signal }) => api.topics(signal) });
  const form = useForm<LotFields>({
    resolver: zodResolver(lotSchema),
    defaultValues: { title: lot?.title ?? '', description: lot?.description ?? '', topic_id: lot ? String(lot.topic_id) : '' },
  });
  const save = useMutation({
    mutationFn: async (values: LotFields) => {
      const body = { ...values, topic_id: Number(values.topic_id) };
      if (!lot) return (await api.createLot(body)).id;
      await api.updateLot(lot.id, body);
      return lot.id;
    },
    onSuccess: async (id) => {
      await refreshLot(client, id);
      if (!lot) navigate(`/lots/${id}/edit`, { replace: true });
    },
  });
  const { errors } = form.formState;
  return <form className="panel form-stack" onSubmit={form.handleSubmit((values) => save.mutate(values))} noValidate>
    <h2>{lot ? 'Основные сведения' : 'Описание лота'}</h2>
    <Field label="Название лота" error={errors.title?.message}><input {...form.register('title')} /></Field>
    <Field label="Тематика" error={errors.topic_id?.message}>
      <select {...form.register('topic_id')} disabled={!topics.data?.length}>
        <option value="">{topics.isPending ? 'Загрузка тематик…' : 'Выберите тематику'}</option>
        {topics.data?.map((item) => <option key={item.id} value={item.id}>{item.name}</option>)}
      </select>
    </Field>
    {topics.isError && <QueryFailure error={topics.error} retry={topics.refetch} />}
    {topics.data?.length === 0 && <p className="muted">Администратору нужно создать хотя бы одну тематику.</p>}
    <Field label="Описание" error={errors.description?.message} hint="До 255 символов">
      <textarea {...form.register('description')} rows={4} />
    </Field>
    <Feedback error={save.error} success={save.isSuccess ? 'Сведения сохранены.' : undefined} />
    <button className="button" type="submit" disabled={save.isPending || !topics.data?.length}>
      {save.isPending ? 'Сохраняем…' : lot ? 'Сохранить изменения' : 'Сохранить черновик'}
    </button>
  </form>;
}

const maxFile = 8 * 1024 * 1024;
function Photos({ lot }: { lot: Lot }) {
  const client = useQueryClient();
  const [target, setTarget] = useState<Photo>();
  const [message, setMessage] = useState('');
  const [formVersion, setFormVersion] = useState(0);
  const [revisions, setRevisions] = useState<Record<number, number>>({});
  const upload = useMutation({
    mutationFn: (body: { file: File; photo?: number; position: number; main: boolean }) =>
      api.uploadPhoto({ lot: lot.id, ...body }),
    onSuccess: async (photo, body) => {
      if (body.photo) {
        setRevisions((previous) => ({ ...previous, [photo.id]: Date.now() }));
        // Refresh the canonical URL so other views also see the replaced photo.
        void fetch(photo.url, { cache: 'reload' }).catch(() => undefined);
      }
      await refreshLot(client, lot.id);
      setTarget(undefined);
      setFormVersion((current) => current + 1);
    },
  });
  const remove = useMutation({
    mutationFn: (photo: number) => api.deletePhoto(lot.id, photo),
    onSuccess: async (_, photo) => {
      if (target?.id === photo) setTarget(undefined);
      await refreshLot(client, lot.id);
    },
  });
  const busy = upload.isPending || remove.isPending;
  const nextPosition = Math.min(10_000, lot.photos.reduce((next, photo) => Math.max(next, photo.position + 1), 0));
  return <section className="panel form-stack">
    <h2>Фотографии</h2>
    <div className="photo-edit-grid">
      {lot.photos.map((photo) => <article key={photo.id}>
        <div className="photo-edit-image"><LotImage src={photo.url + (revisions[photo.id] ? `?v=${revisions[photo.id]}` : '')} alt={lot.title} /></div>
        <p>{photo.is_main ? 'Главная · ' : ''}Порядок {photo.position}</p>
        <div className="photo-actions">
          <button type="button" disabled={busy} onClick={() => setTarget(photo)}>Заменить</button>
          <button type="button" disabled={busy} onClick={() => {
            if (window.confirm('Удалить эту фотографию?')) {
              upload.reset();
              setMessage('');
              remove.mutate(photo.id);
            }
          }}>Удалить</button>
        </div>
      </article>)}
    </div>
    <form className="form-stack" key={`${target?.id ?? 'new'}-${formVersion}`}
      onSubmit={(event) => {
        event.preventDefault();
        const fields = new FormData(event.currentTarget);
        const file = fields.get('file');
        if (!(file instanceof File) || !file.size || file.size > maxFile ||
          (file.type && !['image/jpeg', 'image/png', 'image/webp'].includes(file.type))) {
          setMessage('Выберите файл JPEG, PNG или WebP размером менее 8 МиБ.');
          return;
        }
        setMessage('');
        remove.reset();
        upload.mutate({ file, photo: target?.id, main: fields.get('main') === 'on', position: Number(fields.get('position')) });
      }}>
      <Field label={target ? 'Новый файл для выбранной фотографии' : 'Добавить фотографию'} hint="JPEG, PNG или WebP. До 8 МиБ вместе со служебными данными загрузки.">
        <input name="file" type="file" accept="image/jpeg,image/png,image/webp" required />
      </Field>
      <Field label="Порядок отображения"><input name="position" type="number" min={0} max={10000}
        defaultValue={target?.position ?? nextPosition} required /></Field>
      <label className="check"><input name="main" type="checkbox" defaultChecked={target?.is_main ?? !lot.photos.length} /> Сделать главной</label>
      {message && <p className="field-error" role="alert">{message}</p>}
      <Feedback error={upload.error ?? remove.error} success={upload.isSuccess ? 'Фотография сохранена.' : remove.isSuccess ? 'Фотография удалена.' : undefined} />
      <div className="button-row">
        <button className="button button-outline" disabled={busy}>{upload.isPending ? 'Загружаем…' : target ? 'Заменить фото' : 'Загрузить фото'}</button>
        {target && <button className="button button-quiet" type="button" disabled={busy} onClick={() => setTarget(undefined)}>Отмена</button>}
      </div>
    </form>
  </section>;
}

const scheduleSchema = z.object({
  start: amount, step: amount, deposit: amount,
  starts_at: z.string().refine((value) => Number.isFinite(Date.parse(value)), 'Укажите дату начала'),
  ends_at: z.string().refine((value) => Number.isFinite(Date.parse(value)), 'Укажите дату окончания'),
}).superRefine((value, context) => {
  const start = Date.parse(value.starts_at);
  const end = Date.parse(value.ends_at);
  if (start < Date.now() - 30_000) {
    context.addIssue({ code: 'custom', path: ['starts_at'], message: 'Укажите время в будущем' });
  }
  if (end <= start || end - start > 365 * 86_400_000) {
    context.addIssue({ code: 'custom', path: ['ends_at'], message: 'Торги должны закончиться после начала и длиться не более 365 дней' });
  }
});
type ScheduleFields = z.infer<typeof scheduleSchema>;

function Schedule({ lot }: { lot: Lot }) {
  const client = useQueryClient();
  const navigate = useNavigate();
  const form = useForm<ScheduleFields>({ resolver: zodResolver(scheduleSchema) });
  const publish = useMutation({
    mutationFn: (value: ScheduleFields) => api.createAuction(lot.id, {
      start_price: toKopecks(value.start)!,
      min_step: toKopecks(value.step)!,
      deposit_amount: toKopecks(value.deposit)!,
      starts_at: new Date(value.starts_at).toISOString(),
      ends_at: new Date(value.ends_at).toISOString(),
    }),
    onSuccess: (result) => {
      void refreshLot(client, lot.id);
      navigate(`/auctions/${result.id}`);
    },
  });
  const errors = form.formState.errors;
  return <form className="panel form-stack" onSubmit={form.handleSubmit((value) => publish.mutate(value))} noValidate>
    <h2>{lot.status === 'UNSOLD' ? 'Назначить повторные торги' : 'Выставить на аукцион'}</h2>
    <div className="input-grid">
      <Field label="Начальная цена, ₽" error={errors.start?.message}><input inputMode="decimal" {...form.register('start')} /></Field>
      <Field label="Шаг ставки, ₽" error={errors.step?.message}><input inputMode="decimal" {...form.register('step')} /></Field>
      <Field label="Залог, ₽" error={errors.deposit?.message}><input inputMode="decimal" {...form.register('deposit')} /></Field>
    </div>
    <div className="input-grid">
      <Field label="Дата и время начала" error={errors.starts_at?.message}><input type="datetime-local" {...form.register('starts_at')} /></Field>
      <Field label="Дата и время окончания" error={errors.ends_at?.message}><input type="datetime-local" {...form.register('ends_at')} /></Field>
    </div>
    <small className="muted">Время указывается в часовом поясе устройства.</small>
    <Feedback error={publish.error} />
    <button className="button" disabled={publish.isPending}>{publish.isPending ? 'Публикуем…' : 'Опубликовать аукцион'}</button>
  </form>;
}

export function LotEditor({ creating = false }: { creating?: boolean }) {
  const id = routeId(useParams().id);
  const { data: user } = useSession();
  const lot = useQuery({
    queryKey: keys.lot(id, user?.id),
    queryFn: ({ signal }) => api.lot(id, signal),
    enabled: !creating && Boolean(id),
  });
  if (creating) return <>
    <PageTitle title="Новый лот" text="Сохраните описание, затем добавьте фотографии и назначьте торги."
      back={{ to: '/account/lots', label: 'Мои лоты' }} />
    <div className="content-narrow"><LotForm /></div>
  </>;
  if (!id) return <Empty title="Проверьте адрес лота" />;
  if (lot.isPending) return <Empty loading title="Загружаем лот…" />;
  if (lot.isError) return <QueryFailure error={lot.error} retry={lot.refetch} />;
  if (lot.data.seller_id !== user?.id) return <Empty title="Этот лот принадлежит другому продавцу" />;

  const item = lot.data;
  const editable = canEdit(item);
  const publishable = item.status === 'DRAFT' || item.status === 'UNSOLD';
  return <>
    <PageTitle title={item.title} back={{ to: '/account/lots', label: 'Мои лоты' }}
      action={<Link className="button button-outline" to={`/lots/${item.id}`}>Карточка лота</Link>} />
    <div className="editor-status"><Badge status={item.status} /></div>
    <div className="editor-grid" key={item.id}>
      <div className="stack">
        {editable ? <LotForm lot={item} /> : <Empty title="Редактирование недоступно" text="Сведения и фотографии можно менять до начала торгов." />}
        {publishable && <Schedule lot={item} />}
      </div>
      {editable && <Photos lot={item} />}
    </div>
  </>;
}

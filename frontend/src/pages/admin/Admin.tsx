import { zodResolver } from '@hookform/resolvers/zod';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Link, useNavigate } from 'react-router-dom';
import { useForm } from 'react-hook-form';
import { z } from 'zod';
import { keys } from '../../api/queries';
import { api } from '../../api/services';
import { Feedback, Field, PageTitle, QueryFailure } from '../../components/ui';
import { identifier, text } from '../../features/forms/rules';
import { useSession } from '../../features/session/useSession';

const topicSchema = z.object({ name: text(1, 30) });
const userSchema = z.object({ id: identifier, status: z.enum(['ACTIVE', 'BLOCKED']) });
const dealSchema = z.object({ id: identifier });

export function Admin() {
  const { data: user } = useSession();
  const client = useQueryClient();
  const navigate = useNavigate();
  const list = useQuery({ queryKey: keys.topics, queryFn: ({ signal }) => api.topics(signal) });
  const topic = useForm<z.infer<typeof topicSchema>>({ resolver: zodResolver(topicSchema), defaultValues: { name: '' } });
  const block = useForm<z.infer<typeof userSchema>>({ resolver: zodResolver(userSchema), defaultValues: { status: 'BLOCKED' } });
  const deal = useForm<z.infer<typeof dealSchema>>({ resolver: zodResolver(dealSchema) });
  const create = useMutation({
    mutationFn: api.createTopic,
    onSuccess: () => {
      topic.reset();
      return client.invalidateQueries({ queryKey: keys.topics });
    },
  });
  const update = useMutation({ mutationFn: api.blockUser });
  return <>
    <PageTitle title="Администрирование" action={<Link className="button button-outline" to="/account/deposits">Залоги участников</Link>} />
    <div className="editor-grid">
      <form className="panel form-stack" onSubmit={topic.handleSubmit(({ name }) => create.mutate(name))} noValidate>
        <h2>Тематики</h2>
        {list.isPending && <p className="muted">Загружаем тематики…</p>}
        {list.isError && <QueryFailure error={list.error} retry={list.refetch} />}
        {list.data && <ul className="topic-list">{list.data.map((item) => <li className="chip" key={item.id}>{item.name}</li>)}</ul>}
        <Field label="Название новой тематики" error={topic.formState.errors.name?.message}><input {...topic.register('name')} /></Field>
        <Feedback error={create.error} success={create.isSuccess ? 'Тематика создана.' : undefined} />
        <button className="button" disabled={create.isPending}>Создать тематику</button>
      </form>
      <div className="stack">
        <form className="panel form-stack" onSubmit={block.handleSubmit(({ id, status }) => {
          if (Number(id) === user?.id) {
            block.setError('id', { message: 'Нельзя менять статус своего аккаунта' });
            return;
          }
          update.mutate({ id: Number(id), status });
        })} noValidate>
          <h2>Статус пользователя</h2>
          <Field label="ID пользователя" error={block.formState.errors.id?.message}><input inputMode="numeric" {...block.register('id')} /></Field>
          <Field label="Новый статус"><select {...block.register('status')}><option value="BLOCKED">Заблокирован</option><option value="ACTIVE">Активен</option></select></Field>
          <Feedback error={update.error} success={update.isSuccess ? 'Статус изменён.' : undefined} />
          <button className="button" disabled={update.isPending}>Изменить статус</button>
        </form>
        <form className="panel form-stack" onSubmit={deal.handleSubmit(({ id }) => navigate(`/admin/deals/${id}`))} noValidate>
          <h2>Просмотр сделки</h2>
          <Field label="ID сделки" error={deal.formState.errors.id?.message}><input inputMode="numeric" {...deal.register('id')} /></Field>
          <button className="button button-outline">Открыть сделку</button>
        </form>
      </div>
    </div>
  </>;
}

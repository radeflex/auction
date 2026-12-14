import { zodResolver } from '@hookform/resolvers/zod';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useForm } from 'react-hook-form';
import { z } from 'zod';
import { keys } from '../../api/queries';
import { api } from '../../api/services';
import type { User } from '../../api/types';
import { Badge, Feedback, Field } from '../../components/ui';
import { email, login, password } from '../../features/forms/rules';
import { useSession } from '../../features/session/useSession';

const schema = z.object({ login, email, current: z.string(), password: z.union([z.literal(''), password]) })
  .refine((value) => !value.password || value.current.length > 0, {
    path: ['current'], message: 'Укажите текущий пароль',
  });
type Values = z.infer<typeof schema>;

function ProfileForm({ user }: { user: User }) {
  const client = useQueryClient();
  const form = useForm<Values>({
    resolver: zodResolver(schema),
    defaultValues: { login: user.login, email: user.email, current: '', password: '' },
  });
  const update = useMutation({
    mutationFn: (value: Values) => api.updateMe({
      login: value.login, email: value.email,
      ...(value.password ? { password: value.password, current_password: value.current } : {}),
    }),
    onSuccess: (updated) => {
      client.setQueryData(keys.me, updated);
      form.reset({ login: updated.login, email: updated.email, current: '', password: '' });
    },
  });
  const errors = form.formState.errors;
  return <form className="panel form-stack content-narrow" onSubmit={form.handleSubmit((value) => update.mutate(value))} noValidate>
    <div className="title-row"><h2>Профиль</h2><Badge status={user.status} label={user.role === 'ADMIN' ? 'Администратор' : 'Участник'} /></div>
    <p className="muted">ID пользователя: {user.id}</p>
    <Field label="Логин" error={errors.login?.message}><input autoComplete="username" {...form.register('login')} /></Field>
    <Field label="Email" error={errors.email?.message}><input type="email" autoComplete="email" {...form.register('email')} /></Field>
    <fieldset className="form-stack">
      <legend>Смена пароля</legend>
      <Field label="Текущий пароль" error={errors.current?.message}><input type="password" autoComplete="current-password" {...form.register('current')} /></Field>
      <Field label="Новый пароль" error={errors.password?.message} hint="Оставьте пустым, чтобы сохранить текущий пароль.">
        <input type="password" autoComplete="new-password" {...form.register('password')} />
      </Field>
    </fieldset>
    <Feedback error={update.error} success={update.isSuccess ? 'Профиль обновлён.' : undefined} />
    <button className="button" disabled={update.isPending}>{update.isPending ? 'Сохраняем…' : 'Сохранить профиль'}</button>
  </form>;
}

export function Profile() {
  const { data: user } = useSession();
  return user && <ProfileForm key={user.id} user={user} />;
}

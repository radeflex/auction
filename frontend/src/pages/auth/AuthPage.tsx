import { zodResolver } from '@hookform/resolvers/zod';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { ArrowRight } from 'lucide-react';
import { useForm } from 'react-hook-form';
import { Link, Navigate, useLocation, useNavigate } from 'react-router-dom';
import { z } from 'zod';
import { readCsrf, storeCsrf } from '../../api/client';
import { keys } from '../../api/queries';
import { api } from '../../api/services';
import { Feedback, Field } from '../../components/ui';
import { email, login, password } from '../../features/forms/rules';
import { useSession } from '../../features/session/useSession';

const signingIn = z.object({ login: z.string().trim().min(1, 'Введите логин'), email: z.string(), password: z.string().min(1, 'Введите пароль') });
const signingUp = z.object({ login, email, password });
type Values = z.infer<typeof signingUp>;

export function AuthPage({ signup = false }: { signup?: boolean }) {
  const navigate = useNavigate();
  const location = useLocation();
  const client = useQueryClient();
  const session = useSession();
  const from = location.state?.from;
  const returnTo = typeof from === 'string' && from.startsWith('/') && !from.startsWith('//') && !from.includes('\u005c') ? from : '/account';
  const form = useForm<Values>({
    resolver: zodResolver(signup ? signingUp : signingIn),
    defaultValues: { login: '', email: '', password: '' },
  });
  const auth = useMutation({
    mutationFn: (values: Values) => signup ? api.register(values) : api.login({ login: values.login, password: values.password }),
    onSuccess: async (result) => {
      await client.cancelQueries({ queryKey: keys.me });
      client.removeQueries({ queryKey: keys.private });
      client.removeQueries({ queryKey: ['lot'] });
      storeCsrf(result.csrf_token);
      client.setQueryData(keys.me, result.user);
      navigate(returnTo, { replace: true });
    },
  });
  const reauth = new URLSearchParams(location.search).has('reauth');
  if (session.data && readCsrf() && !reauth) return <Navigate to={returnTo} replace />;
  const errors = form.formState.errors;
  return <section className="auth-page">
    <div className="auth-side"><div><p className="eyebrow">Интернет-аукцион</p>
      <h2>Покупайте и продавайте на торгах.</h2></div></div>
    <div className="auth-main">
      <h1>{signup ? 'Создать аккаунт' : 'Войти в аккаунт'}</h1>
      <p className="muted">{signup ? 'Один аккаунт для покупок и продажи лотов.' : 'Войдите, чтобы управлять лотами и участвовать в торгах.'}</p>
      <form className="form-stack" onSubmit={form.handleSubmit((value) => auth.mutate(value))} noValidate>
        <Field label="Логин" error={errors.login?.message}>
          <input autoComplete="username" {...form.register('login')} />
        </Field>
        {signup && <Field label="Email" error={errors.email?.message}><input type="email" autoComplete="email" {...form.register('email')} /></Field>}
        <Field label="Пароль" error={errors.password?.message}>
          <input type="password" autoComplete={signup ? 'new-password' : 'current-password'} {...form.register('password')} />
        </Field>
        <Feedback error={auth.error} />
        <button className="button" disabled={auth.isPending}>
          {auth.isPending ? 'Подождите…' : signup ? 'Зарегистрироваться' : 'Войти'} <ArrowRight size={17} />
        </button>
      </form>
      <p className="muted">{signup ? 'Уже есть аккаунт?' : 'Ещё нет аккаунта?'}{' '}
        <Link className="text-link" state={location.state} to={signup ? '/login' : '/register'}>
          {signup ? 'Войти' : 'Зарегистрироваться'}
        </Link>
      </p>
    </div>
  </section>;
}

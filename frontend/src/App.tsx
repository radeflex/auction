import { lazy, Suspense, useEffect, useRef } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Bell, Gavel, LogOut, Plus, UserRound } from 'lucide-react';
import { Link, NavLink, Route, Routes, useLocation, useNavigate } from 'react-router-dom';
import { forgetCsrf, httpStatus } from './api/client';
import { accountPageSize, keys } from './api/queries';
import { api } from './api/services';
import { Empty, Feedback } from './components/ui';
import { useSocket } from './features/realtime/useSocket';
import { RequireSession, SessionSync } from './features/session/SessionBoundary';
import { useSession } from './features/session/useSession';
import { Catalog } from './pages/catalog/Catalog';

const AccountLayout = lazy(() => import('./pages/account/AccountLayout').then((module) => ({ default: module.AccountLayout })));
const MyLots = lazy(() => import('./pages/account/AccountLists').then((module) => ({ default: module.MyLots })));
const Deposits = lazy(() => import('./pages/account/AccountLists').then((module) => ({ default: module.Deposits })));
const Deals = lazy(() => import('./pages/account/AccountLists').then((module) => ({ default: module.Deals })));
const Notifications = lazy(() => import('./pages/account/AccountLists').then((module) => ({ default: module.Notifications })));
const Subscriptions = lazy(() => import('./pages/account/AccountLists').then((module) => ({ default: module.Subscriptions })));
const DealDetail = lazy(() => import('./pages/account/DealDetail').then((module) => ({ default: module.DealDetail })));
const AdminDeal = lazy(() => import('./pages/account/DealDetail').then((module) => ({ default: module.AdminDeal })));
const Profile = lazy(() => import('./pages/account/Profile').then((module) => ({ default: module.Profile })));
const Admin = lazy(() => import('./pages/admin/Admin').then((module) => ({ default: module.Admin })));
const AuctionPage = lazy(() => import('./pages/auction/AuctionPage').then((module) => ({ default: module.AuctionPage })));
const AuthPage = lazy(() => import('./pages/auth/AuthPage').then((module) => ({ default: module.AuthPage })));
const LotDetail = lazy(() => import('./pages/lots/LotDetail').then((module) => ({ default: module.LotDetail })));
const LotEditor = lazy(() => import('./pages/lots/LotEditor').then((module) => ({ default: module.LotEditor })));

function Brand() {
  return <Link className="brand" to="/" aria-label="Ставка, главная">
    <span className="brand-icon"><Gavel size={19} aria-hidden="true" /></span><span>ставка<span>.</span></span>
  </Link>;
}

function Header() {
  const { data: user, isPending } = useSession();
  const client = useQueryClient();
  const navigate = useNavigate();
  useSocket(user ? '/ws/notifications' : null, undefined, user?.id);
  const notices = useQuery({
    queryKey: [...keys.notices, user?.id, 0],
    queryFn: ({ signal }) => api.notifications({ limit: accountPageSize, offset: 0 }, signal),
    enabled: Boolean(user),
    refetchInterval: 30_000,
  });
  const unread = notices.data?.some((notice) => !notice.read_at);
  const logout = useMutation({
    mutationFn: async () => {
      try {
        await api.logout();
      } catch (error) {
        if (httpStatus(error) !== 401) throw error;
      }
    },
    onSuccess: async () => {
      await client.cancelQueries({ queryKey: keys.me });
      forgetCsrf();
      client.setQueryData(keys.me, null);
      client.removeQueries({ queryKey: keys.private });
      client.removeQueries({ queryKey: ['lot'], predicate: (query) => query.queryKey[2] !== 0 });
      navigate('/');
    },
  });
  return <header className="site-header">
    <div className="container header-content">
      <Brand />
      <nav className="main-nav" aria-label="Основная навигация">
        <NavLink to="/" end>Каталог</NavLink>
        {user && <NavLink to="/account/lots">Мои лоты</NavLink>}
      </nav>
      <div className="header-actions">
        <Link className="button button-outline header-create" to="/lots/new" aria-label="Выставить лот"><Plus size={17} /> <span>Выставить лот</span></Link>
        {!isPending && (user ? <>
          <NavLink className="header-icon" to="/account/notifications" aria-label={unread ? 'Уведомления, есть непрочитанные' : 'Уведомления'}>
            <Bell size={20} />{unread && <span className="unread-dot" />}
          </NavLink>
          <NavLink className="header-icon" to="/account" aria-label="Личный кабинет" title="Личный кабинет"><UserRound size={20} /></NavLink>
          <button className="header-icon" onClick={() => logout.mutate()} disabled={logout.isPending} title="Выйти" aria-label="Выйти"><LogOut size={19} /></button>
        </> : <Link className="button" to="/login"><UserRound size={17} /> Войти</Link>)}
      </div>
    </div>
    {!!logout.error && <div className="container"><Feedback error={logout.error} /></div>}
  </header>;
}

function RouteScroll() {
  const { pathname, hash } = useLocation();
  const previousPath = useRef(pathname);
  useEffect(() => {
    const changedPage = pathname !== previousPath.current;
    previousPath.current = pathname;
    if (!hash) {
      if (changedPage) window.scrollTo(0, 0);
      return;
    }
    const timer = window.requestAnimationFrame(() => document.getElementById(hash.slice(1))?.scrollIntoView());
    return () => window.cancelAnimationFrame(timer);
  }, [pathname, hash]);
  return null;
}

export function App() {
  return <>
    <SessionSync />
    <RouteScroll />
    <a className="skip-link" href="#main-content">К содержимому</a>
    <Header />
    <main id="main-content" className="container main-content" tabIndex={-1}>
      <Suspense fallback={<Empty loading title="Загружаем страницу…" />}><Routes>
        <Route index element={<Catalog />} />
        <Route path="lots/:id" element={<LotDetail />} />
        <Route path="auctions/:id" element={<AuctionPage />} />
        <Route path="login" element={<AuthPage key="login" />} />
        <Route path="register" element={<AuthPage key="register" signup />} />
        <Route element={<RequireSession />}>
          <Route path="lots/new" element={<LotEditor key="new" creating />} />
          <Route path="lots/:id/edit" element={<LotEditor key="edit" />} />
          <Route path="account" element={<AccountLayout />}>
            <Route index element={<Profile />} />
            <Route path="lots" element={<MyLots />} />
            <Route path="deposits" element={<Deposits />} />
            <Route path="deals" element={<Deals />} />
            <Route path="deals/:id" element={<DealDetail />} />
            <Route path="subscriptions" element={<Subscriptions />} />
            <Route path="notifications" element={<Notifications />} />
          </Route>
        </Route>
        <Route element={<RequireSession admin />}>
          <Route path="admin" element={<Admin />} />
          <Route path="admin/deals/:id" element={<AdminDeal />} />
        </Route>
        <Route path="*" element={<Empty title="Страница не найдена"><Link className="button" to="/">Вернуться в каталог</Link></Empty>} />
      </Routes></Suspense>
    </main>
    <footer className="site-footer"><div className="container footer-content">
      <Brand /><span>Интернет-аукцион</span><Link className="text-link" to="/#catalog">Каталог</Link>
    </div></footer>
  </>;
}

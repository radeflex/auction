import { Bell, Bookmark, Gavel, Handshake, Shield, UserRound, Wallet } from 'lucide-react';
import { NavLink, Outlet } from 'react-router-dom';
import { PageTitle } from '../../components/ui';
import { useSession } from '../../features/session/useSession';

const sections = [
  ['/account', 'Профиль', UserRound],
  ['/account/lots', 'Мои лоты', Gavel],
  ['/account/deposits', 'Залоги', Wallet],
  ['/account/deals', 'Сделки', Handshake],
  ['/account/subscriptions', 'Подписки', Bookmark],
  ['/account/notifications', 'Уведомления', Bell],
] as const;

export function AccountLayout() {
  const { data: user } = useSession();
  return <>
    <PageTitle title="Личный кабинет" />
    <div className="account-grid">
      <nav className="account-nav" aria-label="Личный кабинет">
        {sections.map(([path, label, Icon]) =>
          <NavLink key={path} to={path} end={path === '/account'}><Icon size={18} />{label}</NavLink>)}
        {user?.role === 'ADMIN' && <NavLink to="/admin"><Shield size={18} /> Администрирование</NavLink>}
      </nav>
      <div className="account-main"><Outlet /></div>
    </div>
  </>;
}

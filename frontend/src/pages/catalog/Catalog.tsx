import { useQuery } from '@tanstack/react-query';
import { ArrowDown, ArrowUpRight, Layers3, Plus, Search, X } from 'lucide-react';
import { Link, useSearchParams } from 'react-router-dom';
import { api } from '../../api/services';
import { keys } from '../../api/queries';
import { LotCard } from '../../components/LotCard';
import { Empty, Pagination, QueryFailure } from '../../components/ui';
import { SubscriptionButton } from '../../features/subscriptions/SubscriptionButton';
import { routeId } from '../../utils/format';

const limit = 12;

export function Catalog() {
  const [params, setParams] = useSearchParams();
  const topic = routeId(params.get('topic') ?? undefined);
  const search = params.get('q') ?? '';
  const page = Math.min(routeId(params.get('page') ?? undefined), 1_000_000);
  const topics = useQuery({ queryKey: keys.topics, queryFn: ({ signal }) => api.topics(signal) });
  const lots = useQuery({
    queryKey: [...keys.lots, topic, search, page],
    queryFn: ({ signal }) => api.lots({ topic: topic || undefined, q: search || undefined, limit, offset: limit * page }, signal),
    refetchInterval: 30_000,
  });
  const selectedTopic = topics.data?.find((item) => item.id === topic);
  const names = new Map(topics.data?.map((item) => [item.id, item.name]));

  function filter(next: Record<string, string>) {
    setParams((current) => {
      const updated = new URLSearchParams(current);
      updated.delete('page');
      for (const [key, value] of Object.entries(next)) {
        if (value) updated.set(key, value);
        else updated.delete(key);
      }
      return updated;
    }, { preventScrollReset: true });
  }

  return <>
    <section className="hero">
      <div className="hero-copy">
        <p className="eyebrow"><span className="accent-dot" /> Интернет-аукцион</p>
        <h1>У каждой вещи<br />своя <em>ставка.</em></h1>
        <p className="hero-description">Находите интересные лоты, следите за торгами и выставляйте свои находки на аукцион.</p>
        <div className="hero-actions">
          <a className="button button-accent" href="#catalog">Смотреть лоты <ArrowDown size={17} /></a>
          <Link className="button button-hero-secondary" to="/lots/new">Выставить лот <ArrowUpRight size={17} /></Link>
        </div>
      </div>
    </section>

    <section id="catalog" className="catalog">
      <div className="section-title">
        <div><h2>Каталог лотов</h2><p>Выберите тематику или найдите лот по названию и описанию.</p></div>
        <Link className="button button-outline desktop-action" to="/lots/new"><Plus size={18} /> Создать лот</Link>
      </div>
      <form className="search-bar" key={search} onSubmit={(event) => {
        event.preventDefault();
        filter({ q: String(new FormData(event.currentTarget).get('q') ?? '').trim() });
      }}>
        <Search size={20} aria-hidden="true" />
        <input type="search" name="q" defaultValue={search} aria-label="Поиск по лотам" placeholder="Поиск по лотам" />
        {search && <button className="clear-search" type="button" aria-label="Очистить поиск" onClick={() => filter({ q: '' })}><X size={18} /></button>}
        <button className="button" type="submit">Найти</button>
      </form>
      {topics.isError && <QueryFailure error={topics.error} retry={topics.refetch} />}
      <div className="topic-list" aria-label="Тематики лотов">
        <button className="chip" aria-pressed={!topic} onClick={() => filter({ topic: '' })}><Layers3 size={16} /> Все тематики</button>
        {topics.data?.map((item) => <button key={item.id} className="chip" aria-pressed={topic === item.id}
          onClick={() => filter({ topic: String(item.id) })}>{item.name}</button>)}
      </div>
      {selectedTopic && <div className="catalog-subscription"><SubscriptionButton key={selectedTopic.id} type="topic" id={selectedTopic.id} /></div>}
      {lots.isPending ? <Empty loading title="Загружаем лоты…" /> :
        lots.isError ? <QueryFailure error={lots.error} retry={lots.refetch} /> :
          lots.data.length ? <div className="lot-grid">
            {lots.data.map((lot) => <LotCard key={lot.id} lot={lot} topic={names.get(lot.topic_id)} />)}
          </div> : <Empty
            title={search || topic || page ? 'Лоты не найдены' : 'Каталог пока пуст'}
            text={search || topic || page ? 'Уточните запрос или выберите другую тематику.' : 'Опубликованные лоты появятся здесь.'}>
            {search || topic ? <button className="button button-outline" onClick={() => setParams({})}>Сбросить фильтры</button> :
              !page && <Link className="button button-outline" to="/lots/new"><Plus size={17} /> Создать лот</Link>}
          </Empty>}
      <Pagination page={page} hasNext={lots.data?.length === limit} change={(next) => {
        filter({ page: next ? String(next) : '' });
        document.getElementById('catalog')?.scrollIntoView();
      }} />
    </section>
  </>;
}

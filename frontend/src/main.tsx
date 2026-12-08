import React, { useEffect, useState, type FormEvent, type ReactNode } from 'react';
import { createRoot } from 'react-dom/client';
import { Activity, ArrowRight, BookOpen, CalendarCheck, ChevronRight, CircleAlert, ClipboardList, GraduationCap, LayoutGrid, LogOut, Menu, MessageSquareText, Settings2, ShieldCheck, Sparkles, X } from 'lucide-react';
import { ApiError, api, date, errorText, type Assignment, type Notes, type Stats, type User } from './api';
import { Assignments, Assistant, Knowledge, Reviews, SettingsPage, Monitoring } from './pages';
import './style.css';

type Page = 'home' | 'assistant' | 'knowledge' | 'assignments' | 'reviews' | 'settings' | 'monitor';
const navigation = {
  home: { label: '班级概览', icon: LayoutGrid },
  assistant: { label: '学习助手', icon: MessageSquareText },
  knowledge: { label: '班级讲义', icon: BookOpen },
  assignments: { label: '课程作业', icon: ClipboardList },
  reviews: { label: '错题复习', icon: CalendarCheck },
  settings: { label: '助手与技能', icon: Settings2 },
  monitor: { label: '运行与审计', icon: Activity },
};
const studentPages: Page[] = ['home', 'assistant', 'knowledge', 'assignments', 'reviews'];
const teacherPages: Page[] = ['home', 'knowledge', 'assignments', 'settings', 'monitor'];

function Brand() {
  return <div className="brand"><span className="brand-mark"><GraduationCap size={24} strokeWidth={2.1} /></span><span>Campus<span>Claw</span><small>班级学习工作台</small></span></div>;
}

function Login({ save }: { save: (u: User) => void }) {
  const [demo, setDemo] = useState(false);
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  useEffect(() => { api<{ demo: boolean }>('/config').then(x => setDemo(x.demo)).catch(() => {}); }, []);
  async function signIn(event: FormEvent) {
    event.preventDefault();
    setLoading(true); setError('');
    try { save(await api<User>('/login', 'POST', { username, password })); }
    catch (e) { setError(errorText(e)); }
    finally { setLoading(false); }
  }
  return <main className="login">
    <section className="login-art" aria-label="CampusClaw 班级学习工作台">
      <Brand />
      <div className="login-orbit"><i /><i /><i /><span><BookOpen size={78} strokeWidth={1.25} /></span><b /><b /><b /></div>
      <div className="login-art-copy"><h1>班级学习工作台</h1><p>从课堂讲义开始，找到解题依据，把每次作业变成下一次复习的线索。</p></div>
    </section>
    <section className="login-right">
      <div className="login-form">
        <div className="mobile-brand"><Brand /></div>
        <span className="icon-tile"><GraduationCap size={26} /></span>
        <h2>登录班级</h2><p className="muted">使用教师或学生账号进入工作台。</p>
        <form onSubmit={signIn} className="form-stack">
          <label>账号<input autoComplete="username" value={username} onChange={e => setUsername(e.target.value)} placeholder="输入你的账号" required /></label>
          <label>密码<input autoComplete="current-password" type="password" value={password} onChange={e => setPassword(e.target.value)} placeholder="输入你的密码" required /></label>
          {error && <div className="inline-error" role="alert"><CircleAlert size={17} />{error}</div>}
          <button className="primary login-submit" disabled={loading}>{loading ? '正在登录…' : '登录工作台'} <ArrowRight size={16} /></button>
        </form>
        {demo && <div className="demo-login"><span>本地演示账号</span><div>
          {[['teacher', 'A 班教师'], ['student', 'A 班学生'], ['student-b', 'B 班学生']].map(([key, label]) =>
            <button key={key} type="button" className="outline" onClick={() => { setUsername(key); setPassword('CampusDemo26!'); }}>{label}</button>)}
        </div></div>}
      </div>
    </section>
  </main>;
}

function Overview({ user, go }: { user: User; go: (page: Page) => void }) {
  const [data, setData] = useState<Stats | null>(null);
  const [notes, setNotes] = useState<Notes[]>([]);
  const [tasks, setTasks] = useState<Assignment[]>([]);
  const [error, setError] = useState('');
  useEffect(() => {
    let alive = true;
    Promise.all([api<Stats>('/overview'), api<Notes[]>('/notes'), api<Assignment[]>('/assignments')])
      .then(([s, n, t]) => { if (alive) { setData(s); setNotes(n); setTasks(t); } })
      .catch(e => { if (alive) setError(errorText(e)); });
    return () => { alive = false; };
  }, []);
  const teacher = user.role === 'teacher';
  const cards: { label: string; value: number | undefined; page: Page; icon: typeof BookOpen; tone: string }[] = [
    { label: '班级讲义', value: data?.notes, page: 'knowledge', icon: BookOpen, tone: 'mint' },
    { label: '进行中的作业', value: data?.assignments, page: 'assignments', icon: ClipboardList, tone: 'blue' },
    { label: teacher ? '作业提交' : '待复习错题', value: teacher ? data?.submissions : data?.reviews, page: teacher ? 'assignments' : 'reviews', icon: teacher ? ClipboardList : CalendarCheck, tone: 'sand' },
  ];
  return <>
    <div className="page-heading"><div><h1>班级概览</h1><p>{user.class_name} · {teacher ? '教师工作台' : '学生工作台'}</p></div></div>
    <section className="hero-panel">
      <div className="hero-copy">
        <h2>{teacher ? `你好，${user.name}` : `${user.name}，开始今天的学习`}</h2>
        <p>{teacher ? '在这里管理本班讲义、布置作业，并复核学生的批改结果。' : '查看本班讲义，或请学习助手帮你理清解题思路。'}</p>
        <button className="hero-button" onClick={() => go(teacher ? 'assignments' : 'assistant')}>{teacher ? '管理课程作业' : '打开学习助手'} <ArrowRight size={17} /></button>
      </div>
      <div className="hero-art" aria-hidden="true"><span className="hero-ring first" /><span className="hero-ring second" /><div className="hero-card-back" /><div className="hero-card"><GraduationCap size={56} strokeWidth={1.5} /><i /><i /></div><Sparkles className="hero-sparkle" size={31} /><b /><b /></div>
    </section>
    {error && <div className="inline-error" role="alert">{error}</div>}
    <div className="stat-grid">{cards.map(({ label, value, page, icon: Icon, tone }) => <button className="stat-card card" key={label} onClick={() => go(page)}>
      <span className={`icon-tile ${tone}`}><Icon size={20} /></span><ChevronRight className="stat-arrow" size={16} /><span>{label}</span><strong>{value ?? '—'}</strong>
    </button>)}</div>
    <div className="overview-grid">
      <section className="card list-panel"><header><div><h2>最近更新的讲义</h2><p>本班课程资料</p></div><button className="link-btn" onClick={() => go('knowledge')}>查看全部 <ArrowRight size={14} /></button></header>
        {notes.length ? notes.slice(0, 4).map(n => <button key={n.id} className="list-row" onClick={() => { sessionStorage.setItem('open-note', n.id); go('knowledge'); }}><span className="icon-tile mint small"><BookOpen size={16} /></span><span><strong>{n.title}</strong><small>{date(n.created)} 更新</small></span><ChevronRight size={16} /></button>) : <p className="empty-note">暂无讲义。</p>}
      </section>
      <section className="card list-panel"><header><div><h2>课程作业</h2><p>安排与提交进度</p></div><button className="link-btn" onClick={() => go('assignments')}>查看全部 <ArrowRight size={14} /></button></header>
        {tasks.length ? tasks.slice(0, 4).map(n => <button key={n.id} className="list-row" onClick={() => { sessionStorage.setItem('open-assignment', n.id); go('assignments'); }}><span className="icon-tile blue small"><ClipboardList size={16} /></span><span><strong>{n.title}</strong><small>{date(n.due)} 截止</small></span><ChevronRight size={16} /></button>) : <p className="empty-note">暂无作业。</p>}
      </section>
    </div>
  </>;
}

function Workbench({ user, signedOut }: { user: User; signedOut: () => void }) {
  const pages = user.role === 'teacher' ? teacherPages : studentPages;
  function readPage() {
    const current = window.location.hash.slice(1) as Page;
    return pages.includes(current) ? current : 'home';
  }
  const [page, setPage] = useState<Page>(readPage);
  const [expanded, setExpanded] = useState(false);
  const [logoutError, setLogoutError] = useState('');
  useEffect(() => {
    const sync = () => setPage(readPage());
    window.addEventListener('hashchange', sync);
    return () => window.removeEventListener('hashchange', sync);
  });
  function go(next: Page) { setPage(next); setExpanded(false); window.location.hash = next; window.scrollTo(0,0); }
  async function logout() {
    try { await api('/logout','POST'); }
    catch (e) { if (!(e instanceof ApiError && e.status === 401)) { setLogoutError(errorText(e)); return; } }
    for (const key of ['open-note','open-assignment','review-question']) sessionStorage.removeItem(key);
    window.history.replaceState(null,'',window.location.pathname);
    signedOut();
  }
  let body: ReactNode;
  switch (page) {
    case 'home': body = <Overview user={user} go={go} />; break;
    case 'assistant': body = <Assistant />; break;
    case 'knowledge': body = <Knowledge teacher={user.role==='teacher'} />; break;
    case 'assignments': body = <Assignments teacher={user.role==='teacher'} />; break;
    case 'reviews': body = <Reviews explain={id => { sessionStorage.setItem('review-question',id); go('assistant'); }} />; break;
    case 'settings': body = <SettingsPage />; break;
    case 'monitor': body = <Monitoring />; break;
  }
  return <div className="shell">
    {expanded && <button aria-label="关闭菜单" className="nav-scrim" onClick={() => setExpanded(false)} />}
    <aside className={`sidebar ${expanded ? 'open' : ''}`}>
      <div className="sidebar-brand"><Brand /><button className="icon-btn mobile-close" aria-label="关闭菜单" onClick={() => setExpanded(false)}><X size={20} /></button></div>
      <div className="class-select"><span className="class-avatar"><GraduationCap size={18} /></span><span><strong>{user.class_name}</strong><small>{user.role==='teacher' ? '教师空间' : '学生空间'}</small></span></div>
      <nav aria-label="主菜单">{pages.map(key => { const { icon: Icon, label } = navigation[key]; return <a key={key} href={'#'+key} className={page===key?'active':''} aria-current={page===key?'page':undefined} onClick={() => go(key)}><Icon size={19} strokeWidth={1.8} />{label}{page===key && <ChevronRight size={15} />}</a>; })}</nav>
      <div className="sidebar-foot"><span className="avatar">{user.name.slice(-1)}</span><div><strong>{user.name}</strong><small>{user.role==='teacher'?'教师':'学生'}</small></div><button className="icon-btn" onClick={logout} title="退出登录" aria-label="退出登录"><LogOut size={18} /></button></div>
      {logoutError && <div className="inline-error" role="alert">{logoutError}</div>}
    </aside>
    <div className="workspace">
      <header className="topbar"><div><button aria-label="打开菜单" className="icon-btn mobile-menu" onClick={() => setExpanded(true)}><Menu size={21} /></button><span>班级工作台</span><ChevronRight size={14} /><strong>{navigation[page].label}</strong></div><span className="top-role"><ShieldCheck size={15} />{user.class_name}</span></header>
      <main className="container" key={page}>{body}</main>
    </div>
  </div>;
}

function App() {
  const [user, setUser] = useState<User | null>(null);
  const [loading, setLoading] = useState(true);
  const [error,setError] = useState('');
  function restore() {
    setLoading(true);setError('');
    api<User>('/me').then(setUser).catch(e => { if (!(e instanceof ApiError && e.status===401)) setError(errorText(e)); }).finally(() => setLoading(false));
  }
  useEffect(restore, []);
  if (loading) return <main className="boot"><Brand /><p role="status">正在连接班级工作台…</p></main>;
  if (error) return <main className="boot"><Brand /><p role="alert">{error}</p><button className="primary" onClick={restore}>重新连接</button></main>;
  return user ? <Workbench key={user.id} user={user} signedOut={() => setUser(null)} /> : <Login save={setUser} />;
}
createRoot(document.getElementById('root')!).render(<App />);

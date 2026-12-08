import { useEffect, useRef, useState, type FormEvent, type ReactNode } from 'react';
import { Activity, ArrowRight, BookOpen, CalendarCheck, ChevronLeft, ChevronRight, CircleAlert, ClipboardList, Clock, Download, FileText, Link2, Plus, RefreshCw, Search, Send, ShieldCheck, Sparkles, X } from 'lucide-react';
import { api, askApi, date, errorText, jobName, reviewName, skillName, type Assignment, type EventRow, type Job, type Metrics, type Notes, type Review, type Settings, type Skill, type Source, type Submission, type Tool } from './api';

function Heading({ title, subtitle, action }: { title: string; subtitle: string; action?: ReactNode }) {
  return <div className="page-heading"><div><h1>{title}</h1><p>{subtitle}</p></div>{action}</div>;
}
function ErrorMessage({ text }: { text: string }) {
  return text ? <p className="inline-error" role="alert"><CircleAlert size={17} />{text}</p> : null;
}
function Empty({ icon: Icon, title, text }: { icon: typeof FileText; title: string; text?: string }) {
  return <div className="empty"><span className="icon-tile mint"><Icon size={24} /></span><strong>{title}</strong>{text && <p>{text}</p>}</div>;
}
function Back({ action, children }: { action: () => void; children: ReactNode }) {
  return <button className="link-btn back" type="button" onClick={action}><ChevronLeft size={17} />{children}</button>;
}
function stored(key: string) {
  const value = sessionStorage.getItem(key) || '';
  sessionStorage.removeItem(key);
  return value;
}
function SourceChip({ source, open }: { source: Source; open: (source: Source) => void }) {
  return <button className="source-chip" onClick={() => open(source)}><FileText size={16} /><span><strong>{source.title}</strong><small>片段 {source.part}</small></span><ChevronRight size={15} /></button>;
}
function NoteDetail({ id, excerpt, close }: { id: string; excerpt?: string; close: () => void }) {
  const [item,setItem] = useState<Notes | null>(null);
  const [error,setError] = useState('');
  useEffect(() => {
    let alive=true;
    api<Notes>('/notes/'+id).then(n=>{if(alive)setItem(n);}).catch(e=>{if(alive)setError(errorText(e));});
    return ()=>{alive=false;};
  },[id]);
  const chunks=item?.content?.split(excerpt || '\u0000') ?? [];
  function download() {
    if (!item) return;
    const href=URL.createObjectURL(new Blob([item.content || ''],{type:'text/plain;charset=utf-8'}));
    const anchor=document.createElement('a');
    anchor.href=href;anchor.download=item.title+'.txt';anchor.click();
    window.setTimeout(()=>URL.revokeObjectURL(href),1000);
  }
  return <section className="card detail-card">
    <Back action={close}>返回</Back><ErrorMessage text={error} />
    {item && <><div className="detail-header"><div><h2>{item.title}</h2><p className="muted">{date(item.created)} 上传</p></div><button className="outline" onClick={download}><Download size={17} />下载正文</button></div>
    <div className="note-text">{chunks.length > 1 ? chunks.map((part,i)=><span key={i}>{i>0&&<mark>{excerpt}</mark>}{part}</span>) : item.content}</div></>}
  </section>;
}

export function Knowledge({ teacher }: { teacher: boolean }) {
  const [notes,setNotes]=useState<Notes[]>([]);
  const [selected,setSelected]=useState(()=>stored('open-note'));
  const [source,setSource]=useState<Source|null>(null);
  const [editing,setEditing]=useState(false);
  const [search,setSearch]=useState('');
  const [hits,setHits]=useState<Source[]|null>(null);
  const [title,setTitle]=useState('');
  const [content,setContent]=useState('');
  const [error,setError]=useState('');
  const [busy,setBusy]=useState(false);
  const [loaded,setLoaded]=useState(false);
  const [notice,setNotice]=useState('');
  async function load() {
    try{setNotes(await api<Notes[]>('/notes'));}
    catch(e){setError(errorText(e));}
    finally{setLoaded(true);}
  }
  useEffect(()=>{void load();},[]);
  async function lookup(e:FormEvent) {
    e.preventDefault();setError('');setBusy(true);
    try {setHits(await api<Source[]>('/search?q='+encodeURIComponent(search.trim())));}
    catch(e){setError(errorText(e));}
    finally{setBusy(false);}
  }
  async function publish(e:FormEvent) {
    e.preventDefault();setBusy(true);setError('');
    try {
      const result=await api<Notes & {index: string}>('/notes','POST',{title,content});
      setTitle('');setContent('');setEditing(false);setHits(null);setSearch('');
      setNotice(result.index === 'pending' ? '讲义已发布。向量索引稍后同步，可先使用本地检索。' : '讲义已发布并可检索。');
      await load();
    } catch(e){setError(errorText(e));}
    finally{setBusy(false);}
  }
  return <>
    <Heading title="班级讲义" subtitle="查阅本班资料并定位引用原文。" action={teacher && !editing && !selected && <button className="primary" onClick={()=>{setNotice('');setEditing(true);}}><Plus size={18} />发布讲义</button>} />
    <ErrorMessage text={error}/>{notice&&<p className="notice" role="status">{notice}</p>}
    {selected ? <NoteDetail key={selected} id={selected} excerpt={source?.excerpt} close={()=>{setSelected('');setSource(null);}} />
      : editing ? <section className="card detail-card"><Back action={()=>setEditing(false)}>返回讲义列表</Back><h2>发布本班讲义</h2><form className="form-stack" onSubmit={publish}>
        <label>讲义标题<input value={title} onChange={e=>setTitle(e.target.value)} maxLength={180} required /></label>
        <label>从 TXT 或 Markdown 导入<input type="file" accept=".txt,.md,text/plain,text/markdown" onChange={async e=>{
          const file=e.target.files?.[0];if(!file)return;
          if(file.size>40_000){setError('文件过大，请拆分成较短的讲义。');return;}
          try{setContent(await file.text());if(!title)setTitle(file.name.replace(/\.[^.]+$/,''));setError('');}
          catch(e){setError(errorText(e));}
        }} /></label>
        <label>讲义正文<textarea rows={11} minLength={10} maxLength={10000} value={content} onChange={e=>setContent(e.target.value)} required /></label>
        <div className="button-row"><button className="primary" disabled={busy}><Plus size={17} />{busy?'正在发布…':'发布到本班'}</button><button className="outline" type="button" onClick={()=>setEditing(false)}>取消</button></div>
      </form></section>
      : <><form className="search-bar card" onSubmit={lookup}><Search size={19}/><input aria-label="检索讲义" placeholder="输入关键词，例如：链式法则" value={search} minLength={2} maxLength={240} onChange={e=>setSearch(e.target.value)} required /><button className="primary" disabled={busy}>检索</button>{hits&&<button aria-label="清除搜索" type="button" className="icon-btn" onClick={()=>{setSearch('');setHits(null);}}><X size={19}/></button>}</form>
        {hits!==null?<section className="card detail-card"><h2>检索结果</h2>{hits.length?hits.map(hit=><article className="hit" key={hit.chunk_id}><SourceChip source={hit} open={s=>{setSource(s);setSelected(s.note_id);}}/><p>{hit.excerpt}</p></article>):<Empty icon={Search} title="没有匹配的讲义" text="试试更具体的课堂关键词。"/>}</section>
        :<section className="card list-panel"><header><div><h2>所有讲义</h2><p>{loaded?`共 ${notes.length} 份`:'正在加载…'}</p></div></header>
          {notes.map(n=><button className="list-row" key={n.id} onClick={()=>setSelected(n.id)}><span className="icon-tile mint small"><BookOpen size={17}/></span><span><strong>{n.title}</strong><small>{date(n.created)} 上传</small></span><ChevronRight size={17}/></button>)}
          {loaded&&!notes.length&&<Empty icon={BookOpen} title="本班还没有讲义"/>}
        </section>}</>}
  </>;
}

export function Assignments({ teacher }: { teacher: boolean }) {
  const [items,setItems]=useState<Assignment[]>([]);
  const [selected,setSelected]=useState(()=>stored('open-assignment'));
  const [editing,setEditing]=useState(false);
  const [error,setError]=useState('');
  const [loading,setLoading]=useState(true);
  async function load(){
    try {setItems(await api<Assignment[]>('/assignments'));}
    catch(e){setError(errorText(e));}
    finally{setLoading(false);}
  }
  useEffect(()=>{void load();},[]);
  const current=items.find(x=>x.id===selected);
  return <>
    <Heading title="课程作业" subtitle={teacher?'发布作业、查看本班提交并复核评分。':'查看作业安排、提交答案并跟进批改。'} action={teacher&&!selected&&!editing&&<button className="primary" onClick={()=>setEditing(true)}><Plus size={18}/>发布作业</button>}/>
    <ErrorMessage text={error}/>
    {editing ? <PublishAssignment cancel={()=>setEditing(false)} done={async id=>{setEditing(false);await load();setSelected(id);}}/>
    : current ? <section className="card detail-card"><Back action={()=>setSelected('')}>返回作业列表</Back>
        <div className="detail-header"><div><span className="pill">{current.topic}</span><h2>{current.title}</h2></div><span className="muted with-icon"><Clock size={15}/>{date(current.due)} 截止</span></div>
        <p className="assignment-body">{current.body}</p>
        {teacher?<TeacherSubmissions key={current.id} id={current.id}/>:<StudentSubmission key={current.id} item={current} reload={load}/>}
      </section>
    : <section className="card list-panel"><header><div><h2>全部作业</h2><p>{loading?'正在加载…':`共 ${items.length} 项`}</p></div></header>
      {items.map(item=><button className="list-row" key={item.id} onClick={()=>setSelected(item.id)}><span className="icon-tile blue small"><ClipboardList size={17}/></span><span><strong>{item.title}</strong><small>{item.topic} · {date(item.due)} 截止</small></span><span className="pill">{item.submission?jobName[item.submission.state]:item.due*1000>Date.now()?'进行中':'已截止'}</span><ChevronRight size={17}/></button>)}
      {!loading&&!items.length&&<Empty icon={ClipboardList} title="本班暂无作业"/>}
    </section>}
  </>;
}

function PublishAssignment({cancel,done}:{cancel:()=>void;done:(id:string)=>void}){
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState('');
  async function submit(e:FormEvent<HTMLFormElement>){
    e.preventDefault();setBusy(true);setError('');
    const fields=new FormData(e.currentTarget);
    const get=(key:string)=>String(fields.get(key)||'');
    try{
      const record=await api<Assignment>('/assignments','POST',{title:get('title'),body:get('body'),topic:get('topic'),rubric:get('rubric'),due:Math.floor(new Date(get('due')).getTime()/1000)});
      done(record.id);
    }catch(e){setError(errorText(e));}
    finally{setBusy(false);}
  }
  return <section className="card detail-card"><Back action={cancel}>返回作业列表</Back><h2>发布新作业</h2>
    <form className="form-stack" onSubmit={submit}>
      <div className="field-grid"><label>作业标题<input name="title" maxLength={180} required/></label><label>知识点<input name="topic" maxLength={100} required/></label></div>
      <label>题目要求<textarea name="body" rows={5} minLength={5} maxLength={4000} required/></label>
      <label>批改要点（仅教师和批改服务可见）<textarea name="rubric" rows={3} maxLength={3000} required/></label>
      <label>截止时间<input type="datetime-local" name="due" required/></label>
      <ErrorMessage text={error}/><div className="button-row"><button className="primary" disabled={busy}>{busy?'正在发布…':'发布作业'}</button><button className="outline" type="button" onClick={cancel}>取消</button></div>
    </form></section>;
}

function StudentSubmission({item,reload}:{item:Assignment;reload:()=>Promise<void>}){
  const [answer,setAnswer]=useState('');
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState('');
  const [job,setJob]=useState<Job|null>(null);
  const jobId=job?.id || item.submission?.job_id || '';
  const state=job?.state || item.submission?.state || '';
  useEffect(()=>{
    if(!jobId||!['pending','running'].includes(state))return;
    let active=true;
    let timer:number;
    async function tick(){
      try{
        const current=await api<Job>('/jobs/'+jobId);
        if(!active)return;
        setJob(current);
        if(['pending','running'].includes(current.state)){timer=window.setTimeout(tick,500);}
        else {await reload();}
      }catch(e){if(active)setError(errorText(e));}
    }
    timer=window.setTimeout(tick,350);
    return()=>{active=false;window.clearTimeout(timer);};
  },[jobId,state]);
  async function send(e:FormEvent){
    e.preventDefault();setBusy(true);setError('');
    try{setJob(await api<Job>('/assignments/'+item.id+'/submit','POST',{answer}));await reload();}
    catch(e){setError(errorText(e));}
    finally{setBusy(false);}
  }
  async function retry(){
    setBusy(true);setError('');
    try{setJob(await api<Job>('/jobs/'+jobId+'/retry','POST'));}
    catch(e){setError(errorText(e));}
    finally{setBusy(false);}
  }
  const s=item.submission;
  if(s||job)return <div className="sub-card">
    <div className="detail-header"><h3>我的提交</h3><span className="pill">{jobName[state]||state}</span></div>
    <p className="pre">{s?.answer || answer}</p>
    {s?.grade!==undefined&&s.grade!==null&&<div className="feedback"><strong>{s.grade} / 100 <span>{s.source==='teacher'?'教师复核':'自动批改'}</span></strong><p>{s.feedback}</p></div>}
    {jobId&&<p className="muted job-ref">任务编号 <code>{jobId}</code></p>}
    {state==='failed'&&s?.source!=='teacher'&&<><p className="muted">{job?.error || '自动批改暂未完成，提交已保留。'}</p><button className="outline" onClick={retry} disabled={busy}><RefreshCw size={16}/>重新批改</button></>}
    <ErrorMessage text={error}/>
  </div>;
  if(item.due*1000<=Date.now())return <p className="notice">作业已截止。</p>;
  return <form className="form-stack" onSubmit={send}><label>我的作答<textarea value={answer} onChange={e=>setAnswer(e.target.value)} rows={6} maxLength={6000} placeholder="写下答案和解题过程…" required/></label><ErrorMessage text={error}/><div><button className="primary" disabled={busy}><Send size={16}/>{busy?'正在提交…':'提交作业'}</button></div></form>;
}

function TeacherSubmissions({id}:{id:string}){
  const [items,setItems]=useState<Submission[]>([]);
  const [error,setError]=useState('');
  const [loading,setLoading]=useState(true);
  async function load(){setError('');try{setItems(await api<Submission[]>('/assignments/'+id+'/submissions'));}catch(e){setError(errorText(e));}finally{setLoading(false);}}
  useEffect(()=>{void load();},[id]);
  return <div className="submission-list">
    <div className="detail-header"><h3>学生提交</h3><button className="outline" onClick={load}><RefreshCw size={15}/>刷新</button></div>
    <ErrorMessage text={error}/>
    {loading?<p role="status" className="muted">正在加载…</p>:!items.length&&<Empty icon={ClipboardList} title="暂时没有学生提交"/>}
    {items.map(s=><GradeCard submission={s} key={s.id+':'+s.grade+':'+s.feedback} refresh={load}/>)}
  </div>;
}
function GradeCard({submission:s,refresh}:{submission:Submission;refresh:()=>Promise<void>}){
  const [error,setError]=useState('');
  const [busy,setBusy]=useState(false);
  async function save(e:FormEvent<HTMLFormElement>){
    e.preventDefault();setError('');setBusy(true);
    const form=new FormData(e.currentTarget);
    try{await api('/submissions/'+s.id+'/grade','PATCH',{grade:Number(form.get('grade')),feedback:String(form.get('feedback')||'')});await refresh();}
    catch(e){setError(errorText(e));}
    finally{setBusy(false);}
  }
  return <section className="sub-card"><div className="detail-header"><h3>{s.student}</h3><span className="pill">{s.source==='teacher'?'教师已复核':jobName[s.state]}</span></div><p className="pre">{s.answer}</p>
    <form className="form-stack" onSubmit={save}><div className="grade-fields"><label>分数<input name="grade" type="number" min={0} max={100} defaultValue={s.grade??undefined} required/></label><label>反馈<textarea name="feedback" rows={2} maxLength={3000} defaultValue={s.feedback} required/></label></div>
    <ErrorMessage text={error}/><div><button className="primary" disabled={busy}>保存教师评分</button></div></form></section>;
}

export function Reviews({explain}:{explain:(id:string)=>void}){
  const [items,setItems]=useState<Review[]>([]);
  const [error,setError]=useState('');
  const [loaded,setLoaded]=useState(false);
  async function load(){try{setItems(await api<Review[]>('/reviews'));}catch(e){setError(errorText(e));}finally{setLoaded(true);}}
  useEffect(()=>{void load();},[]);
  return <><Heading title="错题复习" subtitle="保存复习计划，记录你对难点的再次作答。"/><ErrorMessage text={error}/>
    {!loaded?<p className="muted" role="status">正在加载…</p>:!items.length?<section className="card"><Empty icon={CalendarCheck} title="目前没有需要复习的错题" text="低于 80 分的作业会自动出现在这里。"/></section>
      :<div className="stack">{items.map(item=><ReviewCard key={item.id+':'+item.status} item={item} reload={load} explain={explain}/>)}</div>}
  </>;
}
function ReviewCard({item,reload,explain}:{item:Review;reload:()=>Promise<void>;explain:(id:string)=>void}){
  const [error,setError]=useState('');
  const [busy,setBusy]=useState(false);
  async function update(e:FormEvent<HTMLFormElement>){
    e.preventDefault();setError('');setBusy(true);
    const data=new FormData(e.currentTarget);
    const done=String(data.get('attempt')||'');
    const scheduled=new Date(String(data.get('due')||'')+'T23:59:00');
    try{await api('/reviews/'+item.id,'PATCH',{status:done?'done':'planned',due:done?0:Math.floor(scheduled.getTime()/1000),attempt:done});await reload();}
    catch(e){setError(errorText(e));}
    finally{setBusy(false);}
  }
  return <section className="card detail-card"><div className="detail-header"><div><span className="pill">{item.topic}</span><h2>{item.title}</h2></div><span className="pill">{reviewName[item.status]}</span></div><p className="pre">{item.body}</p>
    {item.feedback&&<p className="feedback">{item.feedback}</p>}{item.due>0&&<p className="muted with-icon"><Clock size={16}/>{date(item.due)} 前复习</p>}
    {item.status==='done'?<p className="pre"><strong>再次作答</strong>{'\n'}{item.attempt}</p>:
      <form className="form-stack" onSubmit={update}>{item.status==='suggested'?<label>选择复习日期<input name="due" type="date" required/></label>:<label>再次作答<textarea name="attempt" rows={4} maxLength={6000} required/></label>}
      <ErrorMessage text={error}/><div className="button-row"><button className="primary" disabled={busy}>{item.status==='suggested'?'加入复习计划':'记录本次复习'}</button><button className="outline" type="button" onClick={()=>explain(item.id)}><Sparkles size={16}/>请助手讲解</button></div></form>}
  </section>;
}

export function Assistant(){
  const [reviewId,setReviewId]=useState(()=>stored('review-question'));
  const [question,setQuestion]=useState(reviewId?'请提示这道错题的常见错因和复习思路。':'');
  const [skill,setSkill]=useState<Skill>(reviewId?'review':'guide');
  const [error,setError]=useState('');
  const [text,setText]=useState('');
  const [sent,setSent]=useState('');
  const [notice,setNotice]=useState('');
  const [tool,setTool]=useState('');
  const [mode,setMode]=useState('');
  const [sources,setSources]=useState<Source[]>([]);
  const [focused,setFocused]=useState<Source|null>(null);
  const [busy,setBusy]=useState(false);
  const controller=useRef<AbortController|null>(null);
  useEffect(()=>()=>controller.current?.abort(),[]);
  async function submit(e:FormEvent){
    e.preventDefault();
    if(busy||question.trim().length<2)return;
    const abort=new AbortController();
    controller.current=abort;
    setSent(question.trim());setQuestion('');setText('');setSources([]);setError('');setNotice('');setTool('');setMode('');setBusy(true);
    try{await askApi(question.trim(),skill,reviewId,event=>{
      if(event.type==='meta'){setSources(event.sources||[]);setNotice(event.notice||'');setMode(event.mode||'');setTool(event.tool||'');}
      if(event.type==='delta'){setText(prev=>prev+(event.text||''));}
      if(event.type==='error'){setError(event.text||'回答暂时不可用。');}
    },abort.signal);}
    catch(e){if(!abort.signal.aborted)setError(errorText(e));}
    finally{if(!abort.signal.aborted)setBusy(false);}
  }
  return <><Heading title="学习助手" subtitle="根据本班讲义引导解题，支持查看原文出处。"/>
    {focused?<NoteDetail key={focused.note_id} id={focused.note_id} excerpt={focused.excerpt} close={()=>setFocused(null)}/>:
      <div className="assistant-layout"><section className="card chat-card"><header><span className="icon-tile mint small"><Sparkles size={19}/></span><div><h2>{skillName[skill]}</h2><p>{mode==='demo'?'本地演示 · 使用规则提示':reviewId?'关联当前错题':'本班讲义问答'}</p></div>
        <div className="segmented">{(['guide','review'] as Skill[]).map(k=><button key={k} className={k===skill?'selected':''} type="button" disabled={busy} onClick={()=>{setSkill(k);if(k==='guide')setReviewId('');}}>{skillName[k]}</button>)}</div></header>
        <div className="chat-body">
          {!sent?<Empty icon={Sparkles} title="从一个知识点开始" text="试着输入“幂函数如何求导？”或者“复合函数的链式法则”。"/>:<>
            <div className="bubble user-bubble">{sent}</div><div className="assistant-message"><span className="icon-tile mint small"><Sparkles size={17}/></span><div className="bubble answer-bubble" aria-live="polite">{text||(!error&&busy?'正在查找本班依据…':'')}{tool&&<p className="tool-output"><Link2 size={14}/>{tool}</p>}</div></div>
          </>}
          {notice&&<p className="notice">{notice}</p>}<ErrorMessage text={error}/>
        </div>
        <form className="chat-compose" onSubmit={submit}><input aria-label="输入你的问题" placeholder="输入想了解的知识点…" value={question} onChange={e=>setQuestion(e.target.value)} maxLength={240} required/><button className="primary" disabled={busy||question.trim().length<2}><Send size={16}/>{busy?'回答中':'发送'}</button></form>
      </section><aside className="card source-panel"><header><BookOpen size={19}/><h2>讲义出处</h2></header>
      {sources.length?sources.map(s=><SourceChip key={s.chunk_id} source={s} open={setFocused}/>):<p className="muted">匹配到的本班讲义会显示在这里。</p>}</aside></div>}
  </>;
}

export function SettingsPage(){
  const [value,setValue]=useState<Settings|null>(null);
  const [tools,setTools]=useState<Tool[]>([]);
  const [error,setError]=useState('');
  const [saved,setSaved]=useState(false);
  const [busy,setBusy]=useState(false);
  useEffect(()=>{api<Settings>('/assistant').then(setValue).catch(e=>setError(errorText(e)));},[]);
  async function discover(){
    setBusy(true);setError('');setSaved(false);
    try{setTools(await api<Tool[]>('/mcp/tools'));}
    catch(e){setError(errorText(e));}
    finally{setBusy(false);}
  }
  async function save(e:FormEvent){
    e.preventDefault();setBusy(true);setError('');setSaved(false);
    try{setValue(await api<Settings>('/assistant','PUT',value));setSaved(true);}
    catch(e){setError(errorText(e));}
    finally{setBusy(false);}
  }
  return <><Heading title="助手与技能" subtitle="配置本班提示词、教学技能和受控的学情工具。"/><ErrorMessage text={error}/>
    {value&&<form className="stack" onSubmit={save}>
      <section className="card detail-card"><h2>助手提示词</h2><label>本班回答偏好<textarea rows={4} value={value.prompt} maxLength={2000} onChange={e=>{setSaved(false);setValue({...value,prompt:e.target.value});}} required/></label></section>
      <section className="card detail-card"><h2>教学技能</h2><div className="switch-list">{(Object.keys(skillName) as Skill[]).map(k=><label key={k} className="toggle"><span>{skillName[k]}</span><input type="checkbox" checked={value.skills[k]} onChange={e=>{setSaved(false);setValue({...value,skills:{...value.skills,[k]:e.target.checked}});}}/></label>)}</div></section>
      <section className="card detail-card"><div className="detail-header"><div><h2>MCP 学情服务</h2><p className="muted">在系统登记的项目服务中发现工具，并为对应技能绑定。</p></div><button className="outline" type="button" onClick={discover} disabled={busy}><Link2 size={16}/>发现工具</button></div>
      <label className="toggle"><span>启用班级 MCP 服务</span><input type="checkbox" checked={value.mcp_enabled} onChange={e=>{setSaved(false);setValue({...value,mcp_enabled:e.target.checked});}}/></label>
      {tools.length>0&&<div className="switch-list">{tools.map(t=><label key={t.name} className="toggle"><span>{t.name==='knowledge_hint'?'知识点提示 · 解题引导':'本人错题摘要 · 错题讲解'}<small>{t.description}</small></span><input type="checkbox" checked={value.tools.includes(t.name)} onChange={e=>{setSaved(false);setValue({...value,tools:e.target.checked?[...value.tools,t.name]:value.tools.filter(x=>x!==t.name)});}}/></label>)}</div>}
      {!tools.length&&value.tools.length>0&&<p className="muted">已绑定 {value.tools.length} 项工具。点击发现工具可查看和修改。</p>}</section>
      {saved&&<p className="notice" role="status">本班设置已保存。</p>}<div><button className="primary" disabled={busy}>{busy?'处理中…':'保存班级设置'}</button></div>
    </form>}
  </>;
}

const trendColors = ['#20775a', '#486cb0', '#a1682f'];
function Trend({ label, lines }: { label: string; lines: { name: string; values: number[] }[] }) {
  const canvas = useRef<HTMLCanvasElement | null>(null);
  useEffect(() => {
    const node = canvas.current;
    const ctx = node?.getContext('2d');
    if (!node || !ctx) return;
    const left = 35, top = 13, right = node.width - 12, bottom = node.height - 25;
    const max = Math.max(1, ...lines.flatMap(line => line.values));
    ctx.clearRect(0, 0, node.width, node.height);
    ctx.font = '12px sans-serif';
    ctx.fillStyle = '#61716e';
    ctx.strokeStyle = '#e3e9e6';
    for (const ratio of [0, 0.5, 1]) {
      const point = bottom - ratio * (bottom - top);
      ctx.beginPath(); ctx.moveTo(left, point); ctx.lineTo(right, point); ctx.stroke();
      ctx.fillText(String(Math.round(ratio * max)), 0, point + 4);
    }
    ctx.fillText('55 分钟前', left, node.height - 5);
    ctx.fillText('现在', right - 25, node.height - 5);
    lines.forEach((line, index) => {
      ctx.beginPath(); ctx.lineWidth = 2.6; ctx.strokeStyle = trendColors[index%trendColors.length];
      line.values.forEach((value, point) => {
        const x = left + (right - left) * point / Math.max(1, line.values.length - 1);
        const y = bottom - (bottom - top) * value / max;
        if (point === 0) ctx.moveTo(x, y); else ctx.lineTo(x, y);
      });
      ctx.stroke();
    });
  }, [lines]);
  return <div className="trend"><canvas ref={canvas} width="620" height="145" role="img" aria-label={label + ' ' + lines.map(line => line.name + ' ' + line.values.join('、')).join('；')}/><div className="trend-legend">
    {lines.map((line,i)=><span key={line.name} className={`trend-key key-${i}`}>{line.name}</span>)}
  </div></div>;
}

export function Monitoring(){
  const [metrics,setMetrics]=useState<Metrics|null>(null);
  const [events,setEvents]=useState<EventRow[]>([]);
  const [error,setError]=useState('');
  const [section,setSection]=useState<'metrics'|'audit'>('metrics');
  const [busy,setBusy]=useState(false);
  async function load(){
    setBusy(true);setError('');
    try{const [data,rows]=await Promise.all([api<Metrics>('/metrics'),api<EventRow[]>('/audit')]);setMetrics(data);setEvents(rows);}
    catch(e){setError(errorText(e));}
    finally{setBusy(false);}
  }
  useEffect(()=>{void load();},[]);
  return <><Heading title="运行与审计" subtitle="查看本班技能调用、队列状态和操作记录。" action={<button className="outline" onClick={load} disabled={busy}><RefreshCw size={16}/>刷新</button>}/>
    <div className="segmented section-tabs"><button className={section==='metrics'?'selected':''} onClick={()=>setSection('metrics')}><Activity size={16}/>运行指标</button><button className={section==='audit'?'selected':''} onClick={()=>setSection('audit')}><ShieldCheck size={16}/>审计日志</button></div><ErrorMessage text={error}/>
    {section==='metrics'&&metrics&&<div className="stack">
      <div className="stat-grid">{metrics.skills.map(s=><section className="card metric-card" key={s.skill}><div className="detail-header"><h3>{skillName[s.skill]}</h3><span className="pill">最近 1 小时</span></div>
      <strong>{s.total} <small>次调用</small></strong><p className="muted">失败率 {s.total?(100*s.errors/s.total).toFixed(1):'0'}%</p></section>)}</div>
      <div className="overview-grid">
        <section className="card metric-card"><h3>技能调用量</h3><Trend label="最近一小时的调用量" lines={metrics.skills.map(s=>({name:skillName[s.skill],values:s.buckets}))}/></section>
        <section className="card metric-card"><h3>技能失败率</h3><Trend label="最近一小时的失败率（百分比）" lines={metrics.skills.map(s=>({name:skillName[s.skill],values:s.buckets.map((n,i)=>n?Math.round(100*s.failure_buckets[i]/n):0)}))}/></section>
        <section className="card metric-card"><h3>接口时延 P95</h3><strong>{metrics.p95_ms} <small>ms</small></strong><Trend label="最近一小时的 P95" lines={[{name:'毫秒',values:metrics.latency_buckets}]}/></section>
        <section className="card metric-card"><h3>批改队列深度</h3><strong>{metrics.queue} <small>项</small></strong><Trend label="最近一小时的批改队列深度" lines={[{name:'待处理与运行中',values:metrics.queue_buckets}]}/></section>
      </div>
      <section className="card detail-card"><h2>班级薄弱知识点</h2>{metrics.topics.length?metrics.topics.map(t=><p key={t.topic} className="line-item"><strong>{t.topic}</strong><span className="pill">{t.count} 道错题</span></p>):<p className="muted">当前没有错题记录。</p>}</section>
      <section className="card detail-card"><h2>班级告警</h2><p className="muted">最近 5 分钟某技能失败至少 3 次且错误率达 50% 时，提醒本班教师。</p>{metrics.alerts.length?metrics.alerts.map(n=><p className="notice" key={n.skill}>{date(n.at)} · {skillName[n.skill]}失败率异常，请查看审计日志。</p>):<p className="muted">暂无告警。</p>}</section>
    </div>}
    {section==='audit'&&<section className="card table-wrap">{events.length?<table><thead><tr>{['时间','操作者','班级','事件','目标','结果','耗时'].map(h=><th key={h}>{h}</th>)}</tr></thead><tbody>
      {events.map((row,i)=><tr key={i}><td>{date(row.at)}</td><td><code title={row.actor}>{row.actor.slice(0,8)}</code></td><td>{row.class_id}</td><td>{row.action}</td><td className="audit-target" title={row.target}>{row.target||'—'}</td><td><span className="pill">{row.status}</span></td><td>{row.elapsed_ms} ms</td></tr>)}</tbody></table>:<Empty icon={ShieldCheck} title="暂无审计记录"/>}</section>}
  </>;
}

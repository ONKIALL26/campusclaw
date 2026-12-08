export type User = { id: string; username: string; name: string; role: 'teacher' | 'student'; class_name: string };
export type Notes = { id: string; title: string; content?: string; created: number };
export type Source = { note_id: string; chunk_id: string; title: string; part: number; excerpt: string };
export type Submission = { id: string; student?: string; answer: string; grade: number | null; feedback: string; source: string; job_id: string; state: string; created: number };
export type Assignment = { id: string; title: string; body: string; topic: string; due: number; created: number; submission?: Submission };
export type Job = { id: string; submission_id: string; state: string; attempts: number; error?: string };
export type Review = { id: string; title: string; topic: string; body: string; feedback: string; status: string; due: number; attempt: string };
export type Skill = 'guide' | 'grade' | 'review';
export type Settings = { prompt: string; mcp_enabled: boolean; tools: string[]; skills: Record<Skill, boolean> };
export type Tool = { name: string; description: string };
export type Stats = { notes: number; assignments: number; reviews: number; submissions: number };
export type EventRow = { at: number; actor: string; class_id: string; action: string; target: string; status: string; elapsed_ms: number };
export type Metrics = { skills: { skill: Skill; total: number; errors: number; buckets: number[]; failure_buckets: number[] }[]; p95_ms: number; queue: number; latency_buckets: number[]; queue_buckets: number[]; alerts: { skill: Skill; at: number }[]; topics: { topic: string; count: number }[] };
export type AskEvent = { type: 'meta' | 'delta' | 'error' | 'done'; text?: string; sources?: Source[]; mode?: string; notice?: string; tool?: string };

export class ApiError extends Error {
  constructor(public status: number, message: string) { super(message); }
}

async function response(path: string, method: string, data?: unknown, signal?: AbortSignal) {
  const res = await fetch('/api' + path, {
    method, signal,
    headers: data === undefined ? undefined : { 'Content-Type': 'application/json' },
    body: data === undefined ? undefined : JSON.stringify(data),
  });
  if (!res.ok) {
    const error = await res.json().catch(() => ({}));
    throw new ApiError(res.status, error.error || '请求未完成，请稍后重试。');
  }
  return res;
}

export async function api<T>(path: string, method = 'GET', data?: unknown): Promise<T> {
  return (await response(path, method, data)).json() as Promise<T>;
}

export async function askApi(question: string, skill: Skill, reviewId: string, event: (value: AskEvent) => void, signal: AbortSignal) {
  const res = await response('/ask', 'POST', { question, skill, review_id: reviewId }, signal);
  if (!res.body) throw new Error('浏览器未能接收流式回答。');
  const reader = res.body.pipeThrough(new TextDecoderStream()).getReader();
  let partial = '';
  while (true) {
    const { done, value } = await reader.read();
    if (done) break;
    partial += value;
    const lines = partial.split('\n');
    partial = lines.pop() || '';
    for (const line of lines) if (line.trim()) event(JSON.parse(line) as AskEvent);
  }
  if (partial.trim()) event(JSON.parse(partial) as AskEvent);
}

export const skillName: Record<Skill, string> = { guide: '解题引导', grade: '作业批改', review: '错题讲解' };
export const jobName: Record<string, string> = { pending: '等待批改', running: '正在批改', succeeded: '已完成', failed: '待重试' };
export const reviewName: Record<string, string> = { suggested: '待加入计划', planned: '待复习', done: '已复习' };
export function date(sec: number) {
  if (!sec) return '—';
  return new Intl.DateTimeFormat('zh-CN', { month: 'long', day: 'numeric', hour: '2-digit', minute: '2-digit', hour12: false }).format(new Date(sec * 1000));
}
export const errorText = (error: unknown) => error instanceof Error ? error.message : '操作未完成，请稍后重试。';

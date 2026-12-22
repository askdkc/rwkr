export type Profile = { displayName: string; expiresAt: string }
export type Computer = { id: string; label: string }

export class RequestError extends Error {
  constructor(public status: number) {
    super(status === 401 ? 'アカウント名またはパスワードを確認してください。'
      : status === 429 ? 'ログインの試行が続きました。1分後にもう一度お試しください。'
      : status === 503 ? '現在、認証サーバーに接続できません。時間をおいてお試しください。'
      : '通信に失敗しました。接続を確認して、もう一度お試しください。')
  }
}

export async function request<T>(path: string, data?: object): Promise<T> {
  const response = await fetch('/api/v1/' + path, {
    method: data ? 'POST' : 'GET',
    body: data ? JSON.stringify(data) : undefined,
    headers: data ? { 'Content-Type': 'application/json' } : {},
    signal: AbortSignal.timeout(18_000),
    cache: 'no-store',
    credentials: 'same-origin',
  })
  if (!response.ok) throw new RequestError(response.status)
  return response.status === 204 ? undefined as T : await response.json()
}

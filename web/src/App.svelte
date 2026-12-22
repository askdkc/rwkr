<script lang="ts">
  import { onMount, tick } from 'svelte'
  import { ArrowRight, CircleAlert, Eye, EyeOff, LockKeyhole, LogOut, Monitor, MonitorUp, UserRound } from '@lucide/svelte'
  import { Button } from '$lib/components/ui/button'
  import { Input } from '$lib/components/ui/input'
  import * as Field from '$lib/components/ui/field'
  import * as Alert from '$lib/components/ui/alert'
  import * as Empty from '$lib/components/ui/empty'
  import { Skeleton } from '$lib/components/ui/skeleton'
  import { request, RequestError, type Profile, type Computer } from '$lib/api'
  import Landscape from './Landscape.svelte'

  let profile = $state<Profile | null>(null)
  let computers = $state<Computer[] | null>(null)
  let username = $state('')
  let password = $state('')
  let visible = $state(false)
  let busy = $state(true)
  let checking = $state(true)
  let error = $state('')
  let notice = $state('')
  let heading: HTMLHeadingElement
  let expiry: ReturnType<typeof setTimeout>
  let validUntil = $state(0)

  function reset(message: string) {
    clearTimeout(expiry)
    profile = null
    computers = null
    username = password = error = ''
    visible = false
    notice = message
    validUntil = 0
  }

  function expire() {
    reset('セッションの有効期限が切れました。再度ログインしてください。')
  }

  function problem(e: unknown) {
    if (e instanceof RequestError && e.status === 401 && profile) expire()
    else error = e instanceof RequestError ? e.message : new RequestError(0).message
  }

  async function loadComputers() {
    busy = true
    error = ''
    const current = profile
    try {
      const list = await request<{ computers: Computer[] }>('me/computers')
      if (profile === current) computers = list.computers
    } catch (e) {
      problem(e)
    } finally {
      busy = false
    }
  }

  async function showProfile(user: Profile) {
    profile = user
    validUntil = Date.parse(user.expiresAt)
    expiry = setTimeout(expire, Math.max(0, validUntil - Date.now()))
    await loadComputers()
  }

  async function restore() {
    try {
      await showProfile(await request<Profile>('me'))
    } catch (e) {
      if (!(e instanceof RequestError && e.status === 401)) problem(e)
    } finally {
      checking = busy = false
    }
  }

  onMount(() => {
    void restore()
    return () => clearTimeout(expiry)
  })

  async function login(event: SubmitEvent) {
    event.preventDefault()
    if (busy || !username.trim() || !password) return
    busy = true
    error = notice = ''
    visible = false
    try {
      const result = request<Profile>('auth/login', { username: username.trim(), password })
      password = ''
      await showProfile(await result)
      username = ''
      await tick()
      heading.focus()
    } catch (e) {
      problem(e)
    } finally {
      busy = false
    }
  }

  async function logout() {
    busy = true
    try {
      await request<void>('auth/logout', {})
      reset('ログアウトしました。')
      await tick()
      heading.focus()
    } catch (e) {
      problem(e)
    } finally {
      busy = false
    }
  }
</script>

<svelte:window onfocus={() => { if (profile && Date.now() >= validUntil) expire() }} />
<main>
  <Landscape />
  <header class="wordmark"><MonitorUp size={34} strokeWidth={1.6} />rwkr</header>
  <section class="panel" aria-busy={busy}>
    <div class="eyebrow">REMOTE ACCESS</div>
    <h1 tabindex="-1" bind:this={heading}>{profile ? '登録済みのPC' : 'ログイン'}</h1>
    {#if checking}
      <div aria-label="セッションを確認中" role="status" class="grid gap-5 py-6">
        <Skeleton class="h-12"/><Skeleton class="h-12"/><Skeleton class="h-12"/>
      </div>
    {:else if profile}
      <p class="intro">{profile.displayName} さん</p>
      {#if computers === null}
        {#if busy}<Skeleton class="my-5 h-16"/>{:else}<Button variant="outline" onclick={loadComputers}>一覧を再取得</Button>{/if}
      {:else if computers.length === 0}
        <Empty.Root>
          <Empty.Header>
            <Empty.Media variant="icon"><Monitor /></Empty.Media>
            <Empty.Title>登録されているPCはありません</Empty.Title>
            <Empty.Description>接続先の登録は組織の管理者にご依頼ください。</Empty.Description>
          </Empty.Header>
        </Empty.Root>
      {:else}
        <ul>
          {#each computers as pc (pc.id)}
            <li><Monitor size={21} aria-hidden="true"/>{pc.label}</li>
          {/each}
        </ul>
        <p class="note">現在は登録内容の確認のみ可能です。</p>
      {/if}
      <Button class="w-full h-12 mt-6" variant="outline" disabled={busy} onclick={logout}>
        <LogOut data-icon="inline-start" />ログアウト
      </Button>
    {:else}
      <p class="intro">組織内部のADアカウントを入力してください。</p>
      {#if notice}<p role="status" class="note mb-4">{notice}</p>{/if}
      <form onsubmit={login} method="post" autocomplete="off">
        <Field.Group>
          <Field.Field>
            <Field.Label for="username">アカウント名</Field.Label>
            <div class="control">
              <UserRound aria-hidden="true" size={18} />
              <Input id="username" bind:value={username} placeholder="ユーザー名 または UPN" autocomplete="off" autocapitalize="none" spellcheck={false} required maxlength={256} disabled={busy} class="h-12 pl-11" />
            </div>
          </Field.Field>
          <Field.Field>
            <Field.Label for="password">パスワード</Field.Label>
            <div class="control">
              <LockKeyhole aria-hidden="true" size={18} />
              <Input id="password" bind:value={password} type={visible ? 'text' : 'password'} placeholder="パスワードを入力" autocomplete="off" required maxlength={1024} disabled={busy} class="h-12 pl-11 pr-12" />
              <Button size="icon" variant="ghost" aria-label={visible ? 'パスワードを隠す' : 'パスワードを表示'} aria-pressed={visible} onclick={() => visible = !visible} disabled={busy}>
                {#if visible}<EyeOff/>{:else}<Eye/>{/if}
              </Button>
            </div>
          </Field.Field>
        </Field.Group>
        <Button class="h-12 mt-7 w-full" size="lg" type="submit" disabled={busy || !username.trim() || !password}>
          {busy ? '認証中…' : 'ログイン'}<ArrowRight data-icon="inline-end" />
        </Button>
      </form>
    {/if}
    {#if error}
      <Alert.Root class="mt-4" variant="destructive">
        <CircleAlert /><Alert.Description>{error}</Alert.Description>
      </Alert.Root>
    {/if}
  </section>
  <footer>rwkr<span aria-hidden="true">／</span>リモートアクセス</footer>
</main>

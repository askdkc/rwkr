# rwkr

rwkr は、組織内部の Windows PC を外部から利用するためのリモートアクセスツールです。現在は、Active Directory（AD）アカウントでログインして、自分に割り当てられた PC を確認できます。Go が LDAPS で本人を確認し、Svelte 5 の画面に登録済み PC の表示名を返します。

> **現在は認証と一覧表示を検証するための版です。** PC へのリモート接続や起動はまだできません。多要素認証や端末認証も未実装のため、インターネットには公開しないでください。

| 目的 | 実行するコマンド | 実際の AD |
| --- | --- | --- |
| 手元で模擬 LDAPS のテストと画面のビルドを確認する | `make test` | 不要 |
| Go の実行ファイルと配信用の画面を作る | `make build` | 不要 |
| ドメインコントローラーへの接続と検索権限を確認する | `make check-ldap` | 必要 |
| ログイン画面を起動する | `make run` | 必要 |

[詳細設計書](DESIGN.md)と[実装計画・受入試験](IMPLEMENTATION_PLAN.md)には、今後追加する RDP 中継、WebAuthn、USB 起動、Wake on LAN、管理画面、継続的な権限確認、PostgreSQL の構成も含まれます。

## 1. 準備

プロジェクトのルートで実行します。動作確認環境は macOS arm64、Go 1.26.12、Node.js 26.13.1、npm 11.20.0、make です。`make test` は Go の競合検査を実行するため、CGO と C コンパイラも必要です。初回は Go モジュールと npm パッケージを取得します。Go が PATH にない場合、Makefile は `.tools/go/bin/go` を探します。ツール本体はリポジトリに含まれません。

### AD を使わずに検証する

```sh
make test
make build
```

テストはローカルで一時的な模擬 LDAPS サーバーを起動し、終了時に停止します。ここまでは `.env` がなくても実行できます。実際のログイン画面を使う場合は、次の接続設定に進んでください。

### AD への接続を設定する

```sh
# .env がまだない場合だけ作成する
test -e .env || install -m 600 .env.example .env
chmod 600 .env
```

プロジェクト直下の `.env` をエディターで開き、[設定例](.env.example)を参考に検索用アカウントとドメインコントローラー（DC）を指定します。次の例では読み取り専用アカウントを使用します。各値を試験環境に合わせて変更してください。`.env` は Go が起動時に読み取ります。パスワードをコマンド引数や `web/` 内のファイルに書かないでください。

```dotenv
AD_SERVER_IP=192.0.2.10
AD_ADMIN_PASSWORD='ここに検索用パスワードを設定'
AD_PORT=636
AD_TLS_SERVER_NAME=dc01.example.org
AD_CA_FILE=/etc/rwkr/ad-ca.pem
AD_BIND_USER=svc-rwkr@example.org
AD_BASE_DN='DC=example,DC=org'
AD_ALLOWED_GROUP_DN='CN=RemoteAccess,OU=Groups,DC=example,DC=org'
```

| 項目 | 意味 |
| --- | --- |
| `AD_SERVER_IP` | 必須。AD DSのドメインコントローラーのIP。URL、ポートは含めない |
| `AD_ADMIN_PASSWORD` | 必須。下記の検索用アカウントのパスワード。`$` や `#`、空白を含む場合はシングルクォートで囲む。godotenvの変数展開に注意する |
| `AD_PORT` | 既定は636。指定ポートでも常にTLSから開始する |
| `AD_TLS_SERVER_NAME` | 接続先IPに対して検証する証明書のDNS名。空ならIPそのものを照合する。証明書にIPのSANがない場合は設定が必要 |
| `AD_CA_FILE` | PEM形式の信頼するCA証明書。空ならOSの信頼ストアを使う。指定した場合はこのファイルのCAだけを信頼する |
| `AD_BIND_USER` | 空ならRootDSEの `defaultNamingContext` から `Administrator@ドメイン名` を組み立てる。読み取り用の専用UPNや完全DNを明示可能 |
| `AD_BASE_DN` | 利用者の検索開始位置。空ならRootDSEから取得。特定OUに限定する場合は `OU=Staff,DC=example,DC=org` などを指定 |
| `AD_ALLOWED_GROUP_DN` | 任意。指定時は `memberOf` による直接所属だけに限定。空なら検索範囲内で認証可能な一般利用者が対象。入れ子とプライマリグループは対象外 |

**検索用アカウントと画面で入力する利用者アカウントは別です。** 検索には対象ユーザーの属性を読み取れる専用アカウントを推奨します。`AD_ADMIN_PASSWORD` には `AD_BIND_USER` に対応するパスワードを設定します。検索用アカウントと `sAMAccountName` が `Administrator` のアカウントは、画面からのログインを拒否します。

IP とパスワードだけで接続する場合は、次の条件をすべて満たしてください。

- DC で LDAPS が稼働し、サーバー証明書の SAN に接続先 IP が含まれている。
- Go の実行環境が発行元 CA を信頼している。
- 匿名で RootDSE を参照でき、既定の `Administrator@ドメイン名` が使える。

証明書に DNS 名だけがある場合は、[Microsoft の LDAPS 証明書要件](https://learn.microsoft.com/en-us/windows-server/identity/ad-ds/configure-ldap-signing-certificates)に合わせて `AD_TLS_SERVER_NAME` に DC の FQDN を指定します。匿名照会が制限されている場合は `AD_BIND_USER` と `AD_BASE_DN` の両方を指定してください。証明書検証の無効化や平文 LDAP への切り替えには対応していません。

## 2. 接続確認と起動

```sh
make check-ldap && make run
```

`make check-ldap` で「LDAPS接続、検索用バインド、検索基点の確認に成功しました。」と表示されると、`make run` が画面をビルドし、Go サーバーを起動します。この時点では利用者本人のログインやグループ所属は未確認です。

起動後は [http://127.0.0.1:8080/](http://127.0.0.1:8080/) を開きます。Host と Origin を照合するため、`127.0.0.1` を `localhost` に置き換えず、起動時に表示された URL を使ってください。停止は Ctrl+C です。

ビルド済みなら `./bin/rwkr -check-ldap` と `./bin/rwkr` でも実行できます。別の設定ファイルは `-env /path/to/file` で指定します。設定と台帳の変更は再起動後に反映されます。Vite 単体では AD 認証 API が起動しません。

### HTTPS で試験する

HTTP で起動できるのはループバックアドレスだけです。利用者の資格情報を入力する場合は HTTPS を構成してください。以下は閉じた試験ネットワークでの例です。`-cert` と `-key` にはポータル用の証明書と秘密鍵を指定します。`AD_CA_FILE` は DC の証明書の検証に使用します。

```sh
make build
./bin/rwkr -listen 192.0.2.20:8443 \
  -origin https://portal.example.org:8443 \
  -cert /etc/rwkr/portal-chain.pem -key /etc/rwkr/portal.key
```

## 3. PC の登録とログイン

### PC 台帳を用意する（任意）

台帳を用意する前でもログインを確認できます。その場合は「登録されているPCはありません」と表示されます。PC を表示するには、[サンプル台帳](assignments.example.json)をコピーします。

```sh
test -e assignments.json || install -m 600 assignments.example.json assignments.json
```

次の例のキーを対象ユーザーの AD の `objectGUID` に置き換え、PC の表示名を編集してください。GUID は小文字・ハイフン付きの標準表記、PC の `id` は台帳全体で一意にします。変更後は Go サーバーを再起動します。

```json
{
  "00112233-4455-6677-8899-aabbccddeeff": [
    {"id":"pc-01","label":"業務用PC"},
    {"id":"pc-02","label":"予備PC"}
  ]
}
```

### 本人のアカウントで確認する

1. 本人のアカウント名（`sAMAccountName` または `userPrincipalName`）とパスワードを入力します。
2. 本人の表示名と、割り当てた PC だけが表示されることを確認します。
3. ログアウト後にページを再読み込みし、一覧に戻らないことを確認します。

### 認証 API とセッション

Go は検索用アカウントで有効な利用者を 1 件に絞り、別の LDAPS 接続で本人の DN と入力パスワードを検証します。その DN の `objectGUID` を再取得し、検索時の値と一致した場合だけセッションを発行します。

セッションはサーバーのメモリで 15 分間有効です。Cookie には HttpOnly と SameSite Strict を設定し、HTTPS では Secure を付けます。ログアウトで該当セッションを破棄し、再起動ですべて失効します。**AD 側のアカウント停止は次のログイン時に判定します。**

| API | 動作 |
| --- | --- |
| `POST /api/v1/auth/login` | 同一OriginのJSON `{"username":"aya","password":"…"}` を認証。表示名と期限を返す |
| `GET /api/v1/me` | 本人の表示名とセッション有効期限 |
| `GET /api/v1/me/computers` | 本人のPCのIDと表示名だけを返す |
| `POST /api/v1/auth/logout` | 現在のセッションを失効させる |

利用者認証の失敗は HTTP 401、回数制限は 429、ディレクトリ障害は 503 で返します。ログイン試行は 1 分につき入力名ごとに 5 回、接続元 IP ごとに 30 回までです。この制限があっても AD 側でアカウントがロックされる場合があります。

検索用のパスワードを拒否されると、Go は同じプロセスでの再試行を停止します。自動再起動を繰り返さず、設定を確認してから起動し直してください。

## 4. トラブルシューティング

| 症状 | 確認すること |
| --- | --- |
| `.env` の権限エラー | `chmod 600 .env` を実行し、起動するユーザーがファイルを読めるか確認します。 |
| LDAPS 証明書を検証できない | `AD_TLS_SERVER_NAME` と証明書の SAN、発行元 CA、有効期限、端末の時刻を確認します。 |
| RootDSE を取得できない | `AD_BIND_USER` と `AD_BASE_DN` の両方を明示して、検索用アカウントの読取権限を確認します。 |
| 接続確認は通るがログインできない | 本人のアカウント、検索対象の OU、許可グループへの直接所属、本人による自分の `objectGUID` の読取権限を確認します。 |
| ログイン後に PC が表示されない | 起動ディレクトリ、`assignments.json` のキー、変更後にサーバーを再起動したかを確認します。 |

## 5. 開発と検証

`make test` は Go の静的検査・競合検査付きテスト、Svelte の型検査、Vite ビルドを実行します。模擬 LDAPS では架空のアカウントとテスト用 CA を使います。実際の AD での証明書、ディレクトリのアクセス権、署名・チャネルバインディング、グループ所属は別途検証してください。

- `cmd/rwkr` — サーバー起動と接続確認コマンド
- `internal/ad` — 設定、LDAPS、アカウント検索、本人確認
- `internal/portal` — HTTP、セッション、回数制限、PC一覧
- `web/src` — Svelte 5、shadcn-svelte、ログイン画面と一覧
- `bin/rwkr` と `web/dist` — 配布する実行ファイルと静的アセット。作業ディレクトリからの相対位置を維持する

# rwkr リモートアクセスサービス 詳細設計書

設計案 第1版 ｜ [実装計画・受入試験](IMPLEMENTATION_PLAN.md) ｜ [開発環境の準備](README.md)

## 1. 目的と設計判断

利用者は組織が配布したLinux USBで手元のPCを起動し、ADアカウントとセキュリティキーで本人確認する。接続先は本人に割り当てられた組織内部のWindows PCに限定する。業務ファイルは組織内部に置き、私物PCに画面と操作に必要な一時データだけを送る。端末には組織内部のネットワークへの経路を配布しない。

本書は開発の基準案である。実機で確認した現行環境、次期システムの採用案、検証が必要な条件を分けて記す。実装、ADへの接続試験、本番変更はまだ行っていない。数値はすべて初期提案値で、組織の運用規程・実測値に合わせて確定する。

| 項目 | 現行で確認できたこと | 次期の方針 |
| --- | --- | --- |
| 接続 | alpha Teleworker、Apache CGI、OpenVPNのTAPブリッジ | 外部向けにはHTTPS・WSSのTCP 443だけを公開。組織内部のGuacamoleがRDPを開始 |
| 認証 | pwauth、クライアント証明書、VPNのPAM認証 | AD DSへのLDAPS認証とWebAuthnを必須化。配布媒体の認証は別に扱う |
| 利用者とPC | SQLiteの1行にPC1〜3の登録欄 | ADの不変IDとPC台帳の関連表。1人複数台に対応。初期は1台につき利用者1人 |
| 電源 | Wake on LANの送信実績あり | PCごとの許可と組織内部の中継先を台帳で管理 |
| データ移動 | 現行の制限範囲は未確認 | Guacamole、Windows GPO、Live Linuxの各層で制限し、実データの代わりに検査用文字列で確認 |
| 規模 | 現行のVPNアドレス枠は50。ピーク利用数は不明 | まず同時10台、次に50台を試験。必要容量は測定して決定 |

**初版の利用者体験**は「ポータルのAD認証＋セキュリティキー → 自分のPCを選択 → Windowsの資格情報を入力 → 全画面操作」とする。Windows側も同じADアカウントを使える前提だが、入力は2回になる。ポータル認証時のパスワードをRDP用に保管・再送しない。1回の入力で済むSSOは将来の別設計とする。

### 1.1 守る条件

| ID | 受入条件 |
| --- | --- |
| R01 | 有効なAD利用者、利用許可グループ、登録済みMFA、許可済み媒体の条件がそろったときだけ新規接続できる |
| R02 | 一覧、起動、接続、再接続の全段階で有効な本人の割当を検証する。別人のPCや任意のIPには接続できない |
| R03 | 自宅PCにはVPN・組織内部へのルート・RDP接続先・再利用可能な中継用資格情報を配布しない |
| R04 | 双方向のクリップボード、ファイル、ドライブ、印刷、周辺機器の転送を禁止。接続先PC上での通常のコピーは維持 |
| R05 | 通常利用、異常終了、再起動後に私物PCの内蔵ディスクや配布USBへ業務内容、認証情報、履歴を永続化しない |
| R06 | 利用停止、割当解除、媒体失効、時間切れ、通信断で既存の中継も終了する。失効の上限時間を測定できる |
| R07 | 操作主体、接続先台帳ID、判定、時刻を追跡できる。パスワード、画面、キー入力、チケットを記録しない |
| R08 | 端末・中継・サーバーを更新・復旧でき、旧環境と利用者単位で段階的に切替・切戻しできる |

### 1.2 保証の範囲と導入条件

画面は自宅PCのRAM・GPUに一時的に存在する。カメラ撮影、ハードウェア録画、改変されたファームウェア、記憶した内容の転記までは防げない。組織内部のWindowsから個人メールやクラウドへ送信できる場合は、組織内部のWeb制御、メール規程、DLP、ファイル権限が別途必要になる。機密区分ごとに対象業務を決める。

**USBで正規OSを起動したことと、鍵を所持していることは別の条件**。FIDO2やクライアント証明書単独では起動OSを証明できない。正規OS以外からの利用を技術的に排除する要件がある場合、検証済みTPMによる起動状態の証明、または組織の管理端末に対象を限定する。対応できない私物PCに例外で接続を許可しない。[実装計画のD01〜D03](IMPLEMENTATION_PLAN.md#decisions)で実証前に対象を決める。

<a id="architecture"></a>
## 2. 構成と信頼境界

```mermaid
flowchart LR
  subgraph Home["私物PC"]
    USB["署名済み Debian Live"]
    Browser["Chromium キオスク"]
    USB --> Browser
  end
  subgraph Edge["公開区画"]
    TLS["TLS終端・端末証明書検証"]
  end
  subgraph Service["サービス区画"]
    Go["Go API・認可・WSS中継"]
    DB[("PostgreSQL")]
    Audit["監査保管先"]
    GW["Guacamole Web + JSON認証"]
    GD["guacd / FreeRDP"]
    Go --> DB
    Go --> Audit
    Go --> GW
    GW --> GD
  end
  subgraph Office["組織内部"]
    DC["AD DS / DNS"]
    PC["割当済みWindows PC"]
    WOL["VLAN別の起動中継"]
    Ops["管理用端末"]
  end
  Browser -->|"HTTPS / WSS 443"| TLS
  TLS -->|"内部mTLS"| Go
  Go -->|"LDAPS 636"| DC
  Go -->|"起動要求"| WOL
  WOL -->|"起動 UDP 9・準備確認 TCP 3389"| PC
  GD -->|"RDP 3389 / NLA"| PC
  Ops -->|"管理専用入口"| Go
```

### 2.1 責務

| コンポーネント | 役割 | 禁止事項 |
| --- | --- | --- |
| Debian Live・Chromium | ネットワーク選択、本人確認、画面描画、キー・マウス送信 | 永続プロファイル、任意URL、外部ストレージ利用 |
| TLS終端 | 初回ハンドシェイクで媒体証明書を検証。静的配信、要求サイズ制限、WSS転送 | URL別の証明書再要求、利用者由来の認証ヘッダーの採用 |
| Go | AD・MFA、認可、PC台帳、起動、接続枠、Guacamole連携、切断、監査 | 任意ホストへの汎用プロキシ、独自のRDP実装 |
| Svelte 5 + shadcn-svelte | 利用画面・組織内部の管理画面。描画はguacamole-common-js | ブラウザの情報だけで権限を決定、平文の資格情報保存 |
| PostgreSQL | 権限・利用状態・監査イベントの一貫性を保持 | ADパスワード、Windowsパスワード、動画、平文セッションIDの保管 |
| Guacamole Web・guacd | 限定された接続情報からRDPを開始し、画面・入力を中継 | インターネット公開、利用者による接続定義の編集、共有リンク、任意接続 |
| 組織内部の管理系 | AD、証明書配布、GPO、対象PCのファイアウォール、起動中継 | AD管理者資格情報をアプリに配布 |

初期本番は現行機と分離した新規VM群で構成する。最低でも公開区画、アプリ・DB、RDP中継を別の通信制御単位にする。Guacamole Webとguacdは同じ隔離環境内に置き、guacdはループバックだけにバインドする。GoとGuacamole間は内部mTLSを終端する専用入口を設ける。GoはWebSocketを保持するため、単一ノードの障害時は再接続が必要になる。既存セッションの無停止移動は初版の対象外。

### 2.2 通信許可表

下表の業務通信に限定し、戻り通信は状態追跡で許可する。所有者が環境別の送信元、宛先、証明書名を構成管理する。監視・バックアップ・時刻同期・DNS・証明書失効確認・更新は管理系の明示的な許可先だけに通す。

| 送信元 → 宛先 | 許可 | 条件 |
| --- | --- | --- |
| USB → 公開入口 | TCP 443 | 専用FQDN。HTTPSとWebSocket。新環境に外部向け3389、6800、管理ポートを設けない |
| 公開入口 → Go | TCP 8443案 | 内部mTLS、転送先固定。Goへの直接接続は不可 |
| 管理端末 → 管理入口 | TCP 443 | 組織内部の管理用セグメントに限定。公開用ルーターには管理APIを登録しない |
| Go → 指定DC | TCP 636 | 証明書の名前・チェーン・有効期間を検証。平文LDAPへの切替禁止 |
| Go → PostgreSQL | TCP 5432 | TLS、用途別DBロール、移行用権限は通常プロセスから分離 |
| Go → Guacamoleの内部入口 | TCP 8443案 | 接続認証、対象解決、WSS、トークン破棄のみ |
| Guacamole Web → guacd | TCP 4822 | 同一ホストの隔離空間のみ。分離時は暗号化と送信元制限を再設計 |
| guacd → 登録PC | TCP 3389 | 承認済み対象のみに限定。初版はTCPで検証。AD・運用サーバーは宛先外 |
| Go → 起動中継 → PC | 内部mTLS → UDP 9、TCP 3389 | 登録済みのVLAN・MACへ起動要求。準備確認は当該PCへのTCP接続確認だけに限定し、データを送らず閉じる |

既存のApache・OpenVPNは移行完了まで現行機に残す。新サービスは専用ホスト名で試行し、WebAuthnのRP IDと証明書名を確定してから本登録する。公開入口ではTLS 1.3を優先し、TLS 1.2の併用は互換試験と組織の規程で決める。証明書による認証は入口全体で行う。現行のファイル単位の再ネゴシエーションを引き継がない。[TLS 1.3の仕様](https://www.rfc-editor.org/rfc/rfc8446.html#section-4.6.2)

<a id="identity"></a>
## 3. 利用者・端末の認証と認可

### 3.1 初回登録と紛失時

1. 組織内部の担当者が本人とADオブジェクトを照合し、所属グループと担当PCを登録する。同姓同名、改名、退職者のID再利用を名前だけで判定しない。
2. 配布媒体には個別の管理番号を付ける。初期案は、OS用USBとは別にPIV等のクライアント証明書とFIDO2を扱える非エクスポート型のハードウェアキーを貸与する。Chromiumの証明書選択、PIN入力、WebAuthnの共存を実機検証する。秘密鍵を共通USBイメージに入れない。
3. 利用者は組織内部の登録端末から本番と同じRP ID・許可Originで、本人確認済みの時限登録枠を使いWebAuthnを登録する。登録用のURLには組織内部からのみアクセスできる。予備キーも別IDで管理する。管理者が利用者の秘密鍵を持たない。
4. 紛失時はまず媒体・キー・既存セッションを停止する。証明書を失効し、WebAuthn資格情報も無効化する。再登録は組織内部で本人を再確認する。パスワードだけでMFAを解除できない。媒体とキーを別々に管理し、同一物理キーでの二機能を独立した二つの所持要素とは数えない。

媒体番号は配布台帳上の関連付けであり、コピーされたOSからの接続を識別する根拠にはしない。強制的に起動状態を検証する場合は、接続ごとの使い捨てチャレンジ、端末に紐付く証明鍵、許可した起動測定値、失効台帳を照合し、セッションと結び付ける。検証用基盤なしでこの保証を表示しない。

### 3.2 通常ログイン

1. 入口でクライアント証明書の発行元・用途・期限・失効を検証。外部から渡された証明書情報ヘッダーを削除し、検証済みの識別子だけを内部mTLS経由でGoに渡す。Goも発行者とシリアル番号、登録状態、所有者を照合する。
2. ADへの入力は許可ドメインのUPNに限定する。空パスワードを拒否。読み取り専用アカウントで固定の検索基点から完全一致検索し、フィルター値をライブラリでエスケープする。0件・複数件・別ドメイン参照は拒否する。
3. ユーザー専用の新しいLDAPS接続で本人のバインドを実施し、接続を閉じる。検索用接続と混用しない。誤パスワードを別DCで再試行しない。ADの署名・チャネルバインディング規程を緩めず、Goライブラリとの適合性を先に検証する。適合しなければ組織の既存IdPで認証し、LDAPSを属性照会に限定する案を再審査する。[MicrosoftのLDAPS要件](https://learn.microsoft.com/en-us/windows-server/identity/ad-ds/configure-ldap-signing-certificates)・[チャネルバインディング](https://learn.microsoft.com/en-us/windows-server/identity/ad-ds/ldap-channel-binding)
4. ADの有効状態、期限、利用許可グループと端末の所有者を照合。初版は指定グループへの直接所属を条件とし、入れ子・複数フォレスト・プライマリグループは対象を事前確認する。主キーはADのディレクトリ識別子と[objectGUID](https://learn.microsoft.com/en-us/windows/win32/ad/naming-properties)の組。LDAPのバイナリ表現からUUIDへの変換を一か所に固定する。
5. 120秒有効の仮セッションを発行。WebAuthnで乱数チャレンジ、署名、RP ID、Origin、所有者、利用者検証（UV必須）、期限、未使用を検証する。チャレンジを一度だけ消費し、仮セッションを破棄して新しい本セッションを発行する。[WebAuthn仕様](https://www.w3.org/TR/webauthn-2/)
6. 全段階で認証失敗の外部応答を統一する。送信元・利用者・キー単位で回数制限し、ADロックアウト閾値に達する前に抑制する。資格情報をログ、APM、URL、トレース、再試行キューに入れない。

### 3.3 権限とセッション

| 操作 | 利用者 | 配布・PC管理者 | 監査担当 |
| --- | --- | --- | --- |
| 自分に割当済みのPCの一覧・起動・接続 | 可 | 利用者資格と本人割当が別途必要 | 同左 |
| PC、媒体、割当の変更・強制切断 | 不可 | 組織内部の管理画面で可。自己割当は別担当承認 | 不可 |
| ログの閲覧 | 自分の直近の接続状況のみ | 対応に必要な範囲 | 組織が認めた範囲 |
| 認証の代行・画面の覗き見 | 不可 | 不可 | 不可 |

管理操作は別のセッション、専用ADグループ、再認証を要求する。管理者が自分で入力したPCの登録や割当を単独で承認できない。変更時に差分と理由を残す。緊急停止には承認待ちを設けない。

- Cookieは `__Host-rwkr`、`Secure`、`HttpOnly`、`SameSite=Strict`、`Path=/`、Domain指定なし。推測困難な256ビット乱数を使用し、DBにはダイジェストを保存。CSRFトークンとOrigin検証を併用する。
- 初期値は絶対期限8時間、操作なし15分で中継終了。終了60秒前に警告する。貸与した認証キーの取り外しを検知したら端末は画面を消して中継停止を要求する。鍵の抜去だけで既存のTLS接続は終了しないため、サーバー側の期限と失効監視を併用する。画面更新、ping、定期照会だけで延長しない。操作信号は端末から偽装可能なので絶対期限は別に設ける。ログアウトでCookieと接続枠を無効化する。
- 一覧の結果を認可情報として再利用しない。起動前、接続作成時、トンネル開始直前に、本人・AD・媒体・割当・PCの有効性と版を再評価する。判定不能時は拒否する。

<a id="rdp"></a>
## 4. RDP接続のライフサイクル

```mermaid
sequenceDiagram
  actor U as 利用者
  participant B as キオスク
  participant G as Go
  participant A as AD・台帳
  participant R as 組織内部の起動中継
  participant Q as Guacamole
  participant W as 組織内部のPC
  U->>B: AD認証とセキュリティキー
  B->>G: 認証要求
  G->>A: 本人・利用資格・割当照合
  G-->>B: 本人の表示名とPCの公開ID
  opt 利用者が起動を選択
    B->>G: PCの起動要求
    G->>A: 起動権と割当の検証
    G->>R: 承認済みPCの起動ジョブ
    R->>W: WoL送信と待受の準備確認
    R-->>G: 準備状況
    G-->>B: ジョブの結果
  end
  B->>G: 利用者が接続を選択
  G->>A: 再認可と接続枠確保
  G-->>B: 接続IDと一回限りの開始権
  B->>G: WSS開始
  G->>A: 開始権を消費し権限を再確認
  G->>Q: 署名・暗号化した単一PCの接続定義
  Q-->>G: 内部接続情報
  G->>Q: 内部トンネル開始
  Q-->>G: Windows資格情報の入力要求
  G-->>B: 入力要求を中継
  U->>B: Windows資格情報
  B->>G: WSSで認証応答
  G->>Q: 応答を中継
  Q->>W: RDPサーバー証明書の検証とNLA
  W-->>Q: RDPの画面更新
  Q-->>G: 描画命令
  G-->>B: WSSで画面表示
  G->>Q: 終了時は中継を閉じ、内部認証を破棄
```

起動待ちの間は接続枠や開始権を発行しない。NLAの入力要求と接続準備の詳細な順序は採用版で検証する。図ではTLS終端を省略しており、実際の通信は[通信許可表](#architecture)の経路に限定する。

### 4.1 接続先の決定と起動

- PCの登録項目は組織の資産番号、管理上の表示名、正規FQDN、許可IP、所属VLAN、必要な場合のMAC、RDP証明書の検証方式。利用画面に出すのは公開ID、表示名、利用状態、起動可否だけ。
- 管理者が申請し、別担当者が資産台帳・DNS・Windows証明書と照合して有効化する。名前解決は指定の組織内部のDNSのみ。A/AAAAの全結果が当該PCの承認範囲内にあることを中継側でも検証し、更新中や不一致なら保留にする。初期対象は固定アドレスまたはDHCP予約済みPC。RDP証明書の名前検証用にFQDNを保つ。
- 宛先は承認済みPCの集合に対する送信制限でも保護する。ループバック、リンクローカル、管理系、DC、DB、ゲートウェイ自身は対象外。ポートは3389固定。DNSの変化だけで別PCに接続できないことを試験する。
- 起動要求はPC IDと権限版を含む短命のジョブにする。組織内部の中継は自身の台帳からVLANとMACを引き、重複を排除し送信直前に有効性を確認。初期値は同一PCにつき60秒に1回。未対応端末では起動ボタンを出さない。
- 準備確認は中継側からそのPCのRDP待受だけを最長120秒、5秒間隔で確認する。応答なしを電源OFFと断定しない。起動要求の送信、待受の応答、Windows認証成功を別の事象として記録する。本人の接続操作なしにRDPを開始しない。

### 4.2 GoとGuacamoleの契約

採用案はGoがブラウザとGuacamoleの間で認可・中継を担当する方式。Guacamole Web、JSON認証拡張、guacd、guacamole-common-jsは同一リリースでそろえる。公式1.6.0の資料を設計の基準とし、採用時点の修正版・FreeRDP依存関係・対応OSを確認して固定する。[構成概要](https://guacamole.apache.org/doc/gug/guacamole-architecture.html)・[リリース一覧](https://guacamole.apache.org/releases/)

1. GoがログインセッションとPCを結び付け、接続枠を確保する。本人の開始要求に対し専用の短命Cookieを発行。開始権は30秒有効・1回限定・利用者/セッション/PC/媒体/接続IDに固定する。初版は1ブラウザで1接続だけ認める。
2. Svelteが `guacamole-common-js` で同一Originの `/api/v1/connections/{id}/tunnel` へWSS接続する。GoはCookie、Origin、許可するサブプロトコル、接続状態を照合し、開始権を原子的に消費。ブラウザが指定できる値は上限付き画面サイズ・DPIなどの表示能力に限る。
3. Goは接続ごとの仮名、単一のRDP定義、30秒後の `expires` を含む[Guacamole暗号化JSON認証](https://guacamole.apache.org/doc/gug/json-auth.html)を生成する。公式仕様に準拠した既存ライブラリまたは標準暗号APIを使い、公式実装で相互運用試験を行う。鍵は秘密管理基盤で保管。ブラウザへ渡さず、内部の認証APIにフォームPOSTする。
4. Goは認証結果から対象がちょうど1件であることを確認し、内部トークン、接続識別子、データソースを使ってGuacamole Webへのトンネルを確立する。`token`、`GUAC_ID`、`GUAC_TYPE`、`GUAC_DATA_SOURCE` はGoが決定し、外部からの同名値は拒否。内部URLとクエリもログに残さない。Webアプリの内部APIはバージョン依存なので専用アダプターに閉じ、更新ごとに[実装との契約](https://github.com/apache/guacamole-client/blob/1.6.0/guacamole/src/main/java/org/apache/guacamole/tunnel/TunnelRequest.java)を試験する。
5. Goは確立した単一のWSSだけを双方向に中継する。RDPやGuacamoleのプロトコルを独自実装しない。Guacamoleの管理UI、任意接続、共有、録画、SFTP、他プロトコル、代替HTTPトンネルの公開は行わない。フレームと未送信キューの上限、書込み期限を設定し、遅い端末でメモリが増え続けないようにする。
6. Windowsのユーザー名とドメインは承認済みAD情報から決める。パスワードは接続定義から省き、[クライアントの入力要求](https://guacamole.apache.org/doc/guacamole-common-js/Guacamole.Client.html)で入力させる。初版では要求されたパスワード以外の接続パラメーター変更を受け付けない。資格情報はTLS終端・Go中継・Guacamoleのメモリを通るので、これらも機密情報の取扱区画に含める。
7. Windows側のログオン権も本人に限定する。Guacamole側の固定ユーザー名とNLA入力要求が両立すること、別名への変更ができないことを最初の実証で確認する。満たせなければ試行を止める。証明書検証やNLAの解除、パスワード保存で迂回しない。

**実装前に確認する点**。暗号化JSONの有効期限が制限するのは認証データの受付期間。発行済みトークンや接続中のトンネルはGoが別途失効させる。標準Webアプリの内部APIで必要な制約を満たせない場合は、[公式のトンネル実装用API](https://guacamole.apache.org/doc/gug/writing-you-own-guacamole-app.html)を使う小さな内部アダプターを再設計する。変更時は判断理由と試験を残す。

### 4.3 RDPポリシー

[GuacamoleのRDP設定](https://guacamole.apache.org/doc/gug/configuring-guacamole.html)に従い、以下をサーバー固定値とする。接続先、ドメイン、ユーザー名は別途Goが注入する。利用者による上書きを認めない。

```json
{
  "protocol": "rdp",
  "parameters": {
    "port": "3389",
    "security": "nla",
    "ignore-cert": "false",
    "disable-copy": "true",
    "disable-paste": "true",
    "enable-drive": "false",
    "enable-printing": "false",
    "disable-audio": "true",
    "enable-audio-input": "false",
    "enable-sftp": "false"
  }
}
```

組織内部のCAの信頼設定を中継環境に配布し、対象PCのFQDNと一致する証明書を発行する。未知のCA、期限切れ、名前不一致で接続を拒否する。自己署名証明書を一律に許可しない。音声、クリップボード、ファイル受信のUIも提供しない。画面のリサイズ、日本語キーボード、IME、マルチモニターの扱いは実機試験し、初版は単一画面をサポートする。

### 4.4 状態遷移と失効

| 状態 | 遷移先 | 条件・処理 |
| --- | --- | --- |
| `reserved` | `opening` / `expired` / `closed` | 台帳と監査を同時に確定。30秒以内に本人のWSS開始を1件だけ受理 |
| `opening` | `active` / `failed` / `closed` | 内部認証とトンネル確立。準備失敗・入力待ち超過は120秒以内に解放 |
| `active` | `closing` | 中継確立を表す。Windowsログオン成功は別記録。切断、失効、期限、障害を監視 |
| `closing` | `closed` / `cleanup_pending` | 新規入出力を止め、両側WSSを閉じ、トークンを無効化。下流の解放を確認 |
| `cleanup_pending` | `closed` | 残存セッションを照合。破棄を確認できるまで同じ接続枠を再利用しない |
| `closed` / `expired` / `failed` | なし | 理由と終了時刻を保存。再接続は新しい認可から行う |

- 1利用者・1PCにつき同時1枠。DBの部分一意制約で競合を止める。外部通信を待つ間はDBトランザクションを保持しない。開始前後で権限版を比較し、途中変更なら閉じる。
- ノードは保持中のトンネルを接続IDで管理。強制切断はDB更新と通知を併用し、通知欠落に備え5秒ごとにDBを照合。DBへの生存確認が15秒途絶えた時点で中継を止める。アプリ起因の失効は確定後15秒以内を目標とする。
- ADの利用資格は開始時と接続中60秒ごとに再照会。参照DCへの無効化反映後、照会期限を含む90秒以内に終了する。AD複製遅延は別に測定し、緊急時はGo側の停止も併用。DC障害で資格の最終確認から90秒を超えたら終了する。
- WSSの疎通断は15秒間隔の確認、45秒以内の検知を初期値とする。中継プロセス異常終了時に残る枠は回収処理で調べる。Guacamole停止時も旧トークンでの再開は許さない。
- **切断とWindowsサインアウトは異なる**。切断後に組織内部のPCがロックされることを確認し、切断済みセッションの終了時間は未保存作業への影響を考慮してGPOで決める。通常の終了で強制サインアウトやPC電源断は行わない。

<a id="data"></a>
## 5. データモデル

PostgreSQLを正本とする。主キーは原則UUID、時刻は `timestamptz` でUTC保存、画面は日本時間。権限の変更には `revision bigint` を使い、監査対象を物理削除せず失効日時を設定する。以下は論理スキーマである。

| テーブル | 主要列 | 制約・索引 |
| --- | --- | --- |
| `principals` | id, directory_id, object_guid, upn, display_name, disabled_at, revision | UNIQUE(directory_id, object_guid)。UPN変更とアカウント再作成を区別 |
| `devices` | id, asset_tag, owner_id, issuer_id, serial, image_policy, expires_at, revoked_at | UNIQUE(issuer_id, serial)。所有者FK。再発行は新規行 |
| `webauthn_credentials` | id, principal_id, device_id, credential_id, public_key, sign_count, revoked_at | credential_id一意。秘密鍵は保持しない |
| `computers` | id, asset_no, label, fqdn, vlan_id, wol_mac, wol_allowed, state, revision | 資産番号・正規FQDN一意。MACは起動許可時必須 |
| `computer_addresses` | computer_id, address, approved_at, retired_at | addressはinet、現役アドレス重複禁止 |
| `assignments` | id, principal_id, computer_id, valid_from, valid_until, revoked_at, revision | 有効期間は開始を含み終了を含まない。PC単位に期間重複を排除。本人別有効期間索引 |
| `change_requests` | id, actor_id, target_id, base_revision, change, reviewer_id, decision, reason | 申請と承認は別人。版不一致は再申請。変更内容は許可項目に限定 |
| `auth_challenges` | id, principal_id, device_id, purpose, challenge_hash, expires_at, consumed_at | 仮セッション・目的別、期限付き条件更新で一度だけ消費 |
| `sessions` | id, secret_hash, principal_id, device_id, mfa_at, last_action_at, expires_at, revoked_at | secret_hash一意。利用者・端末ごとの失効を索引化 |
| `request_keys` | actor_id, operation, key_hash, payload_hash, resource_id, expires_at | 主体・操作・キーで一意。認証要求は対象外。期限後に削除 |
| `wake_jobs` | id, computer_id, assignment_id, session_id, acl_revision, state, requested_at, finished_at | 同一PCの直近ジョブをロックして重複抑止 |
| `connections` | id, session_id, principal_id, computer_id, assignment_id, acl_revision, state, node_id, lease_until, started_at, closed_at, reason | 生存中のprincipal_idとcomputer_idにそれぞれ部分一意索引。期限索引 |
| `launch_grants` | connection_id, secret_hash, expires_at, consumed_at | connection_idが主キー。未使用・期限内・本人一致の条件付きUPDATE |
| `audit_events` | event_id, occurred_at, actor_id, device_id, computer_id, connection_id, action, result, reason_code, request_id | 追記専用。時刻と主体で検索。業務内容を含めない |
| `outbox` | id, event_id, kind, created_at, delivered_at, attempts | 監査転送と切断通知用。受信側はevent_idで重複排除 |

有効な割当の判定には有効期間、利用者・媒体・PCの状態、AD資格を含める。割当の変更・媒体失効は対象行をロックし、権限版の更新、関連する開始権の失効、切断指示、監査を1トランザクションで確定する。開始失敗時は未使用の枠も回収する。監査の永続化に失敗したら新たに権限を与えない。緊急切断は監査障害時でも実行し、別経路で警報を上げる。

<a id="api"></a>
## 6. APIと画面

パスは `/api/v1` 基準。JSONはUTF-8、外部IDは不透明なUUID。変更系にCSRF対策を適用し、起動・接続予約・管理申請の作成には `Idempotency-Key` を要求する。同一主体・同じキー・同じ内容なら同じリソース状態を返し、別内容なら409。秘密値を再発行しない。再取得できない開始権は失効を待つか本人が枠を取り消す。管理更新は `If-Match` と版番号を使う。

| メソッドとパス | 入力 → 成功応答 | 認可・失敗時 |
| --- | --- | --- |
| `POST /auth/login` | UPN、パスワード → 200、仮CookieとWebAuthn要求 | 媒体認証必須。失敗理由を統一 |
| `POST /auth/webauthn/finish` | 仮Cookie、署名応答 → 200、本Cookie、絶対期限 | 未使用チャレンジと本人を検証 |
| `GET /me` | 本Cookie → 表示名、期限、接続状態 | 失効済みは401 |
| `GET /me/computers` | 本Cookie → 本人のPC一覧 | 割当なしは200と空配列。他人の台帳情報は返さない |
| `POST /computers/{id}/wake` | 空オブジェクト → 202、ジョブID | 起動権、直近の起動、割当版を確認 |
| `GET /wake-jobs/{id}` | 本人のジョブID → 200、状態、次回照会秒数 | 待受応答と起動要求の送信を区別 |
| `POST /connections` | computerId、表示寸法 → 201、接続ID、開始期限、開始Cookie | 割当と同時利用枠を検証。無効な宛先項目は拒否 |
| `GET /connections/{id}/tunnel` | WSS Upgrade → 101 | Origin、本人、端末、開始権を照合。アップグレード前に拒否判定 |
| `GET /connections/{id}` | 本人の接続ID → 200、状態、失効理由区分 | 内部トークンは返さない |
| `DELETE /connections/{id}` | 本人の接続ID → 202、切断受付 | 冪等。終了確認まで枠を保持 |
| `POST /auth/logout` | 本Cookie → 204 | 全開始権と当該セッションを失効。残存中継を終了 |

組織内部向けの専用入口の `/admin/v1` には `GET /principals`、`GET /computers`、`GET /assignments`、`GET /devices`、`GET /connections`、`GET /audit-events` を設ける。検索は許可列とカーソルで制限する。変更は `POST /changes` と `POST /changes/{id}/approve` または `/reject`、緊急時は `POST /devices/{id}/revoke`、`POST /principals/{id}/suspend`、`POST /connections/{id}/terminate` で行う。登録者本人のWebAuthn登録は組織内部からのみアクセスできる `/api/v1/enrollment/options` と `/api/v1/enrollment/finish` を使う。いずれもPOSTで、登録許可の用途、本人、時限性を検証する。

**利用者の一覧応答例**（架空の値）

```json
{
  "computers": [
    {
      "id": "3b830470-0617-4562-bfae-84c04fdb43ff",
      "label": "業務用PC",
      "availability": "unknown",
      "canWake": true
    }
  ]
}
```

**エラー契約**。応答は `code`、利用者向けの `message`、問い合わせ用の `requestId` だけを基本とする。400は不正入力、401は認証失敗・期限切れ、403は利用停止、404は未割当を含む参照不可、409は同時接続・版競合、429は回数超過、503は依存サービス停止。内部のホスト名、LDAP診断、生の例外を表示しない。WSS開始後の障害は機密を含まない終了区分と状態APIで伝える。

| 画面 | 必要な操作と失敗時の動き |
| --- | --- |
| 起動・ネットワーク | 日本語の無線LAN選択、有線、時刻確認、終了。時刻不正や証明書エラー時に警告を無視して進めない |
| ログイン | UPN、パスワード、キー操作を順に案内。PINとADパスワードを区別。失敗・取消時に入力を消去 |
| 自分のPC | 表示名と「接続可能／応答未確認／起動待ち／利用中／利用停止」。割当なしの場合は窓口と照会番号を表示。起動と接続は別操作 |
| 接続中 | 全画面、常に呼び出せる切断メニュー、残り時間、IME案内。自動で別PCに再接続しない。中継終了時に描画面を即座に消去 |
| 終了 | 「切断」「ログアウトして電源を切る」「Windowsのサインアウト」の違いを説明。回線断でキオスクから抜けない |
| 組織内部での管理 | 台帳照会、割当差分と承認、貸与・失効、接続状況、強制切断、監査照会。失敗・保留を明示し未確定操作を成功表示しない |

キーボードだけでログインから終了まで操作可能にする。状態は色と文字で伝える。拡大表示、フォーカス移動、全画面解除後のキオスク維持、JIS配列と日本語入力を実機確認する。ブラウザの自動入力・パスワード保存をポリシーで停止する。CSPで外部リソース、埋め込み、外部へのフォーム送信を制限し、機密応答を `Cache-Control: no-store` とする。セッション情報をLocal StorageやService Workerに置かない。

<a id="endpoint"></a>
## 7. 端末と情報持ち出し対策

### 7.1 配布USB

- [Debian Live](https://live-team.pages.debian.net/live-manual/html/live-manual.en.html)のビルド定義を管理し、必要なファームウェア、ネットワーク設定UI、Chromium、日本語フォント、キー連携機能だけを組み込む。更新は署名したイメージ単位。利用者権限でOSを書き換えられない構成にする。
- Secure Bootから署名済み起動イメージ、カーネル・initramfs・起動引数、ルートFSの検証値まで信頼をつなぐ。読み取り専用ルートを[dm-verity](https://docs.kernel.org/admin-guide/device-mapper/verity.html)等で検証する。ハッシュの基準値も署名対象に含める。起動検証に失敗したら利用を停止し、管理者向け復旧画面にする。未署名の旧版には切り替えない。
- 私物PCのファームウェア設定変更やSecure Boot無効化を前提にしない。対応機種、鍵の信頼経路、USB起動時のディスク暗号化回復画面への影響、Wi-Fi、ファンクションキーを検証する。対応できない機種には管理端末を用意する。
- OSディスクだけを識別し、内蔵ディスク・追加ストレージの自動マウント、swap、休止、永続overlay、クラッシュダンプ、永続ログを停止。内蔵NVMe・SATA等は可能な限り認識対象から外し、キオスクユーザーにブロックデバイス権限を付けない。ローカルディスクへの書き込みを実測する。
- ホーム、ブラウザプロファイル、キャッシュ、Wi-Fi設定、ログ、一時ファイルはサイズ制限付きtmpfs。ログアウトで画面を消し、ブラウザプロセスを終了して一時領域を破棄する。次の利用者にプロファイルを使い回さない。メモリ不足時はセッションを終了し、ディスク退避しない。
- 非特権ユーザーとブラウザサンドボックスを維持。キオスク専用コンポジターで端末、仮想コンソール、任意アプリ、開発者ツール、ダウンロード、印刷、ファイル選択、画面共有・録画・撮影の通常経路を制限。キーボード、マウス、必要な認証デバイスだけを許可し、複合USBのストレージ機能を許可しない。
- USBからの通信を専用入口と必要最小限のDHCP、DNS、時刻同期、失効確認に絞る。IPv4・IPv6両方に適用。初版はブラウザ認証が必要な公衆Wi-Fiに対応しない。利用者が任意のWebサイトに遷移できる例外を設けない。
- 更新は組織内部で旧媒体を回収し、検証済みの署名版を再配布する方式から始める。版、配布先、回収、失効、イメージダイジェスト、SBOMを記録する。自己申告の版番号だけで準拠判定しない。

### 7.2 Windowsとゲートウェイの二重制御

AD参加、RDP受入対応エディション、更新適用済み、NLA有効、組織内部のCA証明書、対応するログオン権を前提とする。[WindowsのRDP要件](https://learn.microsoft.com/windows-server/remote/remote-desktop-services/remotepc/remote-desktop-allow-access)を確認し、試験用OUで先行適用する。

| 持ち出し経路 | Guacamole・端末 | 組織内部のWindows |
| --- | --- | --- |
| 文字・画像・ファイルのコピー | 双方向の転送を拒否、クリップボードUIなし | GPOでクリップボードのリダイレクト禁止 |
| ファイルの直接転送 | ドライブ、SFTP、ドラッグ＆ドロップ、アップロード・ダウンロードを停止 | ドライブ・対応PnPデバイスのリダイレクト禁止 |
| PDF印刷、周辺機器 | 仮想印刷、ローカル印刷、USB共有、マイク、音声を停止 | プリンター、COM、LPT、録音、不要なデバイスの転送を禁止 |
| 画面の保存 | 通常の撮影操作・録画・ブラウザ保存を制限、録画ファイルを生成しない | 組織の機密区分に応じて表示対象・業務を制限 |
| 組織内部のPCからの二次転送 | 利用規程と監査 | 私用メール・Webストレージ等は組織内部の出口対策を適用 |
| RDPの直接接続 | 私物PCに組織内部のネットワークへの経路なし | 受信元を新中継と起動中継の準備確認用送信元に限定。併用期間は旧経路を試験対象ごとに明示し、終了時に削除 |

GPOは「コンピューターの構成 → 管理用テンプレート → Windows コンポーネント → リモート デスクトップ サービス → リモート デスクトップ セッション ホスト → デバイスとリソースのリダイレクト」およびプリンター関連ポリシーを確認する。設定の有無に加えて、適用結果と実際の転送拒否を保存する。[Microsoftのポリシー一覧](https://learn.microsoft.com/en-us/windows/client-management/mdm/policy-csp-admx-terminalserver)

<a id="operations"></a>
## 8. 運用・障害・監査

### 8.1 依存先の障害に対する動作

| 事象 | 新規利用 | 既存接続・復旧 |
| --- | --- | --- |
| AD停止・証明書検証失敗 | 認証・起動・接続不可 | 最終資格確認から90秒以内に中継終了。復旧後再認証 |
| DB停止 | 新規発行・権限変更不可 | 15秒以内に中継停止。復旧時に残存枠を照合 |
| 起動中継停止 | 起動不可、起動済みPCへの接続は可 | 操作中の画面には影響させない |
| Guacamole・Goの再起動 | 準備完了まで受付停止 | 画面消去。内部の接続残存を照合後、本人が再認可して再開 |
| 監査転送先停止 | DBへの監査書込みが可能な間は継続 | outboxで再送。上限到達で新規停止、警報 |
| 媒体紛失・利用者停止 | 即時拒否 | 該当トンネルを終了、証明書・資格情報を停止。代替媒体を本人確認後に発行 |

### 8.2 追跡と保守

- 記録対象は認証成否、媒体検証、権限判定、PC起動、接続の開始・終了・理由、割当変更、承認、強制切断、更新。利用者向けの照会番号から関連イベントを追えるようにする。ゲートウェイ経由でWindows側の送信元が集約されるため、Windowsのログオン記録と時刻・対象PC・主体を突合する。
- 監査の検索権限を分離。保持期間は90日を仮値とし、組織の規程で確定する。アクセスログはクエリ、Cookie、本文、証明書全文、ADエラー原文を出さない。例外、プロキシ、APM、guacd、コアダンプも検査する。監査転送先では追記専用保管を行う。
- 監視項目はAD照会時間・失敗率、同時接続、接続待ち、トンネル終了理由、切断遅延、起動時間、WSS送受信量、CPU・メモリ、監査滞留、証明書残日数。利用者名・PC名をメトリクスのラベルに入れない。証明書は30/14/7日前、失効遅延や残存枠は検知時に通知する。
- Go、Web、guacd、FreeRDP、Chromium、Live OSを更新対象とし、署名・依存部品・SBOMを保管。デプロイ時は新規受付を止め、既存接続を期限付きで終了してから切り替える。DB変更は旧版が読める列追加、移行、検証、後日の旧列削除に分ける。
- DBは暗号化バックアップと継続アーカイブで復旧時点目標15分、復旧時間目標4時間を仮置きする。秘密鍵・CA・JSON共有鍵は別保管。復元直後は接続受付を閉じ、全セッション・開始権を破棄し、ADと最新の失効記録を再照合。失効済み端末・割当を復活させない。
- 専用の検証区画で四半期ごとに復元、証明書更新、旧版への切戻し、媒体再発行を演習する。現行のパスワード、秘密鍵、ユーザーセッションを次期環境へ移植しない。

容量、障害試験、段階移行、合否の記録方法は[実装計画](IMPLEMENTATION_PLAN.md)で定義する。

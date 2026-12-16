# BitCraft Monitor

[English](README.md) | 日本語

[BitCraftSync](https://relay.bitcraftsync.app) コミュニティリレーを通じて
BitCraftのアカウントを見守る、Windows向けの非公式オーバーレイです。プレイヤーの
行動やクラフト、採取などを確認し、完了時に通知を受け取れます。

BitCraft Monitorはゲームクライアントを操作せず、入力を送信せず、ゲームへのログインも
必要ありません。ブラウザクライアントが利用するものと同じ公開リレーデータを使います。

![2つのアカウントを表示したBitCraft Monitor](resources/screenshot.ja.png)

## インストール

1. [GitHub Releases](https://github.com/hu-ja-ja/BitCraft_Monitor/releases) を開きます。
2. 最新のリリースの「Assets」から `bitcraft-monitor-setup-<バージョン>-amd64.exe` を
   ダウンロードします。
3. ダウンロードしたファイルを実行し、画面の案内に従ってインストールします。
4. 起動したら、設定画面で確認したいプレイヤー名を追加します。

インストール版は、署名済みのGitHubリリースから自動更新されます。

**初回起動時に警告が表示された場合**

WindowsのAuthenticode署名が付いていないため、Microsoft Defender SmartScreenが
「Windows によって PC が保護されました」と表示することがあります。「詳細情報」を
選択してから「実行」を押すと起動できます。

**必要な環境**

- Windows 10または11。
- BitCraftをボーダーレスまたはウィンドウモードで起動してください。排他フル
  スクリーンには対応していません。
- 設定画面で追加するプレイヤー名が必要です。

初回起動時に、レシピ、アイテム、建築物、バフ、生物などの静的なゲームデータを約11 MB
ダウンロードしてローカルにキャッシュします。以降はキャッシュを使い、古くなったときに
更新します。データが利用可能になるまでは、名前の代わりにIDを表示します。

**ファイルの保存先**

- 設定: `%APPDATA%\BitCraft Monitor\config.json`
- キャッシュ: `%LOCALAPPDATA%\BitCraft Monitor`
- ログ: `%APPDATA%\BitCraft Monitor\logs\monitor.log`

## 機能

### アカウントの確認

- 1つのパネルで、複数リージョンにまたがる複数アカウントを確認できます。
- 各アカウントのオンライン状態、体力、スタミナを確認できます。
- クラフト中のプロジェクトと進捗を確認できます。
- 建築と地形変更の進捗を確認できます。
- 採集ノードとその体力を確認できます。
- アクティブバフと残り時間を確認でき、ホバーすると効果の詳細が表示されます。
- パッシブクラフトの進行状況を確認できます。

### オーバーレイ

- パネルをロックすると、ロック解除ボタン以外はクリックに反応せず、背後のゲームを
  操作できます。

### 通知

- スタミナが満タンになると通知します。
- パッシブクラフトが完了すると通知します。
- クラフトが完了すると通知します。
- 建築や地形変更が完了すると通知します。
- 採集ノードが枯渇すると通知します。
- 移動が終わると通知します。
- 通知をクリックすると、対応するゲームウィンドウを前面に表示します。
- ウィンドウへのフォーカスが無効、または一致するウィンドウがない場合は、代わりに
  オーバーレイを表示します。

### 言語

- UIを英語または日本語に切り替えられます。
- UIの言語とは別に、ゲーム内の名前をゲーム公式の翻訳で表示できます。

## ゲームウィンドウの照合

通知をクリックすると、BitCraft Monitorは対応するゲームウィンドウを探します。次の順で
照合します。

1. **Windowキー:** アカウントごとに設定でき、Windowsのユーザー名またはSandboxieの
   サンドボックス名と照合します。
2. **ネイティブインスタンスID:** `bitcraft-preview` の設定にあるエンティティIDが
   アカウントと一致し、設定されたWindowsユーザー名がゲームプロセスと一致する場合。
3. **ネイティブインスタンスのニックネーム:** ニックネームがプレイヤー名と一致し、
   設定されたWindowsユーザー名がゲームプロセスと一致する場合。
4. **Sandboxie名:** サンドボックス名がプレイヤー名と一致する場合。
5. **未割り当てのウィンドウ:** 複数のゲームウィンドウが開いていて、ほかの追跡中
   アカウントが使用していないウィンドウが1つだけの場合。
6. **ウィンドウが1つの場合:** このアカウントだけがオンラインで、開いているゲーム
   ウィンドウも1つだけの場合。

## 開発

Windowsと、固定版Goツールチェーン（1.27.5）を管理する
[mise](https://mise.jdx.dev/)が必要です。

```sh
mise install
mise run dev
```

その他の開発コマンド:

```sh
mise run test
mise run build   # build/windows-amd64/ に本番ビルドを出力
```

## 謝辞

- プレイヤー検索、リージョン情報、ライブゲームデータ:
  [BitCraftSync](https://relay.bitcraftsync.app)
- ゲーム公式ローカライズCSVのコミュニティミラー:
  [Brico CDN](https://cdn.brico.app)

BitCraftSyncはコミュニティ運営のサービスのため、利用可否はリレーの稼働状況に左右
されます。

## 制限事項

- ゲームデータはリレーのテーブルから取得します。ゲームの更新でテーブルやカラムの
  構成が変わると、アプリの更新まで表示の一部に影響することがあります。
- 現在のクラフト、採集、攻撃、建築、地形変更の情報を表示します。それ以外のプレイヤー
  行動は表示しません。
- バフには、ゲーム内のアイコンコードに対応づけた汎用のLucideアイコンを使います。
  ゲーム本来のアートワークではありません。
- 翻訳がない場合やミラーが古い場合は英語名を表示します。
- 公開クラフトプロジェクト（`craft_set_public`）とクレーム全体のビューには対応して
  いません。
- Windows Authenticode署名は行っていません。

## ライセンス

BitCraft MonitorはMozilla Public License 2.0（`LICENSE`参照）でライセンスされて
います。

サードパーティコンポーネント:

- [MyGo](https://github.com/egoist/mygo) - MIT License
- [coder/websocket](https://github.com/coder/websocket) - ISC License
- [Lucide](https://lucide.dev/) - ISC License
- [golang.org/x/sys](https://pkg.go.dev/golang.org/x/sys) - BSD 3-Clause License
- Go標準ライブラリ - BSD 3-Clause License

BitCraftはClockwork Labsのゲームです。本プロジェクトはClockwork Labsまたは
BitCraftSyncのメンテナとは提携しておらず、承認も受けていません。

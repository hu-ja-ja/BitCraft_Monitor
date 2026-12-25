import { defineConfig } from 'astro/config';
import starlight from '@astrojs/starlight';

const site = process.env.SITE_URL ?? 'https://hu-ja-ja.github.io';
const base = process.env.SITE_BASE ?? '/BitCraft_Monitor';

export default defineConfig({
  site,
  base,
  integrations: [
    starlight({
      title: 'BitCraft Monitor',
      description:
        'An unofficial Windows overlay for monitoring BitCraft accounts through the BitCraftSync community relay.',
      favicon: '/favicon.png',
      customCss: ['./src/styles/custom.css'],
      defaultLocale: 'root',
      locales: {
        root: { label: 'English', lang: 'en' },
        ja: { label: '日本語', lang: 'ja' },
      },
      sidebar: [
        {
          label: 'User Guide',
          translations: { ja: 'ユーザー向け' },
          items: [
            {
              slug: 'notifications',
              label: 'Notification Reference',
              translations: { ja: '通知リファレンス' },
            },
            {
              slug: 'display',
              label: 'Display and Window Reference',
              translations: { ja: '表示とウィンドウのリファレンス' },
            },
            {
              slug: 'settings',
              label: 'Settings, Filters, and Persistence',
              translations: { ja: '設定・フィルタ・保存' },
            },
            {
              slug: 'data-and-privacy',
              label: 'Data, Network, and Local Files',
              translations: { ja: 'データ・通信・ローカルファイル' },
            },
          ],
        },
        {
          label: 'Developer',
          translations: { ja: '開発者向け' },
          items: [
            {
              slug: 'dev/state-and-events',
              label: 'State, Idle Detection, and Events',
              translations: { ja: '状態とイベント' },
            },
            {
              slug: 'dev/relay-engine',
              label: 'Relay Engine and Traffic',
              translations: { ja: 'リレーエンジン' },
            },
            {
              slug: 'dev/static-data',
              label: 'Static Game Data and Localization',
              translations: { ja: '静的ゲームデータ' },
            },
            {
              slug: 'dev/adding-features',
              label: 'Adding a Feature',
              translations: { ja: '機能追加手順' },
            },
          ],
        },
      ],
      social: [
        {
          icon: 'github',
          label: 'GitHub',
          href: 'https://github.com/hu-ja-ja/BitCraft_Monitor',
        },
      ],
    }),
  ],
});

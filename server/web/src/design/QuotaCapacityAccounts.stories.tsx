import type {Meta,StoryObj} from '@storybook/react-vite';
import {ReviewApp} from './ReviewApp';

const meta={
 id:'too-769-capacity-accounts',title:'功能场景/账号容量预测',component:ReviewApp,
 parameters:{layout:'fullscreen',docs:{disable:true}},
 args:{initialPath:'/quota?provider=codex',scenario:'current',ticket:'TOO-769',previewTitle:'账号模块 · 末尾折叠容量预估'},
} satisfies Meta<typeof ReviewApp>;
export default meta;
type Story=StoryObj<typeof meta>;
export const AccountPage:Story={name:'01 完整账号页 · 预测与 Credits'};
export const Unknown:Story={name:'02 完整账号页 · 账号待确认',args:{scenario:'unknown'}};
export const Antigravity:Story={name:'03 AGY · 当前模型容量',args:{initialPath:'/quota?provider=agy'}};
export const Mobile:Story={name:'04 完整账号页 · 390px',globals:{viewport:{value:'mobile',isRotated:false}}};

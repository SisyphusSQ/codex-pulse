import {afterEach,describe,expect,it,vi} from 'vitest';
import {cleanup,render,screen,waitFor,fireEvent} from '@testing-library/react';
import {App,ConfigProvider} from 'antd';
import {ReviewApp} from './ReviewApp';

vi.mock('../components/Chart',()=>({default:({label}:{label:string})=><div role="img" aria-label={label}/> }));
afterEach(cleanup);
describe('current production pages in Storybook',()=>{
 it('keeps the collapsible forecast at the end of the full selected account',async()=>{
  render(<ConfigProvider><App><ReviewApp initialPath="/quota?provider=codex"/></App></ConfigProvider>);
  const toggle=await screen.findByRole('button',{name:'模型额度容量预估'});
  expect(toggle).toHaveAttribute('aria-expanded','false');
  const detail=document.querySelector('.quota-detail .ant-card-body')!;
  expect(detail.lastElementChild).toHaveClass('quota-capacity');
  expect(screen.queryByText('GPT-6 Astra')).not.toBeInTheDocument();
  fireEvent.click(toggle);
  expect(await screen.findByText('GPT-6 Astra')).toBeInTheDocument();
  expect(toggle).toHaveAttribute('aria-expanded','true');
  fireEvent.click(toggle);
  expect(toggle).toHaveAttribute('aria-expanded','false');
  expect(document.body.textContent).not.toContain('中心数据读取失败');
 });
 it.each([
  ['/','用量概览','年度用量汇总'],
  ['/usage/models','模型分析','用量模型'],
  ['/usage/sources','采集来源','来源与覆盖'],
  ['/quota','账号','Credits 余额与消耗'],
  ['/quota?provider=agy','账号','Gemini 配额池'],
  ['/projects','项目','项目列表'],
  ['/sessions','会话','会话列表'],
  ['/pricing','价目表','价目平台'],
  ['/devices','设备与授权','刷新设备'],
 ])('renders %s through the current session contract',async(path,title,marker)=>{
  render(<ConfigProvider><App><ReviewApp initialPath={path}/></App></ConfigProvider>);
  await screen.findByRole('heading',{level:1,name:title});
  await waitFor(()=>expect(document.body.textContent).not.toContain('浏览器授权读取失败'));
  await waitFor(()=>expect(document.querySelector(`[aria-label="${marker}"]`)??screen.queryByText(marker)).not.toBeNull());
  expect(document.querySelector('.app-layout')).not.toBeNull();expect(document.querySelector('.ds-studio')).toBeNull();
 });
 it('renders the actual pairing screen',async()=>{
  render(<ConfigProvider><App><ReviewApp scenario="anonymous"/></App></ConfigProvider>);
  expect(await screen.findByRole('button',{name:'配对并进入'})).toBeInTheDocument();
 });
 it('renders AGY recorded tokens and model usage section in Storybook preview',async()=>{
  render(<ConfigProvider><App><ReviewApp initialPath="/quota?provider=agy"/></App></ConfigProvider>);
  expect(await screen.findByText('1984万')).toBeInTheDocument();
  expect(await screen.findByRole('button',{name:'本周期模型用量'})).toBeInTheDocument();
 });
});

import {MemoryRouter} from 'react-router-dom';
import {OperationNotifications} from '../components/OperationNotifications';
import {QueryNotifications} from '../components/QueryNotifications';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClientProvider } from '@tanstack/react-query';
import { createQueryClient } from '../App';
import { api } from '../api/client';
import type { ProjectRecord, SessionRecord } from '../api/records';
import { partialCoverage, summaryFixture } from '../test/statisticsFixture';
import Projects from './Projects';
import Sessions from './Sessions';

vi.mock('../components/Chart',()=>({default:()=> <div>合成趋势图</div>}));
const fetcher=vi.fn<typeof fetch>();
const success=(data:unknown)=>new Response(JSON.stringify({code:200,data}));
const summary=summaryFixture();
const session=(id:string,title:string):SessionRecord=>({id,provider:'codex',session_id:`raw-${id}`,title,session_kind:'session',project_id:'a'.repeat(64),project_group_id:'a'.repeat(64),project_name:'合成项目',created_at_ms:1790812800000,last_active_at_ms:1790812800000,collected_at_ms:1790812800000,complete:false,conflict:true,sources:[],totals:{...summary.totals,total_tokens:'10',sessions:1}});
const project=(id:string,name:string):ProjectRecord=>({id,name,members:[id],machines:[],totals:summary.totals,last_active_at_ms:null,conflict:false});
const records=(items:unknown[],page=1,total=30)=>({items,page:{page,limit:25,total},totals:summary.totals,coverage:partialCoverage,range:summary.range,scope:'global_deduplicated'});
beforeEach(()=>{api.setSession({client_id:'synthetic',name:'合成',purpose:'admin',csrf:'synthetic-csrf',expires_at_ms:null});fetcher.mockReset();vi.stubGlobal('fetch',fetcher);});
afterEach(()=>{vi.unstubAllGlobals();vi.restoreAllMocks();});
describe('server records and explicit project relationship',()=>{
 it.each(['sessions','projects'] as const)('retains cached %s records and selected details on failed refresh',async kind=>{
  const id='a'.repeat(64),title='保留的记录';
  fetcher.mockImplementation(async path=>{
   const url=new URL(String(path),'http://localhost');
   if(url.pathname==='/api/v1/devices/status')return success([]);
   if(url.pathname===`/api/v1/${kind}/${id}`)return success(kind==='sessions'?{session:session(id,title),range:summary.range,trend:[],tools:[],skills:[],coverage:partialCoverage}:{project:project(id,title),sessions:records([]),trend:[],models:[]});
   return success(records([kind==='sessions'?session(id,title):project(id,title)]));
  });
  render(<OperationNotifications><QueryClientProvider client={createQueryClient()}><QueryNotifications /><MemoryRouter>{kind==='sessions'?<Sessions />:<Projects />}</MemoryRouter></QueryClientProvider></OperationNotifications>);
  const user=userEvent.setup();await user.click(await screen.findByRole('button',{name:title}));
  await screen.findByRole('heading',{name:title});
  fetcher.mockImplementation(async path=>String(path).includes('/devices/status')?success([]):new Response('',{status:503}));
  await user.click(screen.getByRole('button',{name:'刷新'}));
  await screen.findByText(`${kind==='sessions'?'会话':'项目'}列表读取失败`);
  expect(screen.getByRole('button',{name:title,hidden:true})).toBeInTheDocument();
  expect(screen.getByRole('heading',{name:title})).toBeInTheDocument();
  expect(screen.queryByText('数据未能读取')).not.toBeInTheDocument();
  expect(document.querySelector('.ant-alert')).toBeNull();
 });
 it('opens a descendant and returns to the root without changing the range',async()=>{
  const root='a'.repeat(64),child='b'.repeat(64);
  fetcher.mockImplementation(async path=>{
   const url=new URL(String(path),'http://localhost');
   if(url.pathname==='/api/v1/devices/status') return success([]);
   if(url.pathname.endsWith('/'+root) || url.pathname.endsWith('/'+child)){
    const isRoot=url.pathname.endsWith('/'+root);
    return success({session:session(isRoot?root:child,isRoot?'根任务':'子任务'),range:summary.range,trend:[],tools:[],skills:[],coverage:partialCoverage,
     tree_usage:isRoot?{own_tokens:'10',descendant_tokens:'20',tree_tokens:'30',children:[{session_key:child,own_tokens:'20',tree_tokens:'20'}]}:null});
   }
   return success(records([session(root,'根任务')]));
  });
  render(<OperationNotifications><QueryClientProvider client={createQueryClient()}><MemoryRouter initialEntries={['/sessions?provider=codex&codex_role=main']}><Sessions /></MemoryRouter></QueryClientProvider></OperationNotifications>);
  const user=userEvent.setup();await user.click(await screen.findByRole('button',{name:'根任务'}));
  await user.click(await screen.findByText(/直接子代理/));
  await user.click(screen.getByRole('button',{name:new RegExp(child.slice(0,12))}));
  await screen.findByRole('heading',{name:'子任务'});
  await user.click(screen.getByRole('button',{name:'返回父会话'}));
  await screen.findByRole('heading',{name:'根任务'});
  const detailURLs=fetcher.mock.calls.map(([path])=>new URL(String(path),'http://localhost')).filter(url=>url.pathname.endsWith('/'+child)||url.pathname.endsWith('/'+root));
  expect(detailURLs.every(url=>!url.searchParams.has('codex_role'))).toBe(true);
  expect(new Set(detailURLs.map(url=>url.search)).size).toBe(1);
 });
 it('paginates and searches on Server, keeps full totals, opens escaped session details',async()=>{
  const unsafe='<img src=x onerror=alert(1)>';
  fetcher.mockImplementation(async path=>{
   const url=new URL(String(path),'http://localhost');
   if(url.pathname==='/api/v1/devices/status')return success([]);
   if(url.pathname==='/api/v1/sessions/two')return success({session:session('two',unsafe),range:summary.range,trend:[],tools:[],skills:[],coverage:partialCoverage});
   const page=Number(url.searchParams.get('page')??1);return success(records([session(page===1?'one':'two',page===1?'第一页会话':unsafe)],page));
  });
  render(<OperationNotifications><QueryClientProvider client={createQueryClient()}><MemoryRouter><Sessions /></MemoryRouter></QueryClientProvider></OperationNotifications>);
  await screen.findByRole('button',{name:'第一页会话'});
  expect(screen.getByText('90071992.5亿')).toBeInTheDocument();
  const user=userEvent.setup();await user.click(screen.getByTitle('Next Page'));
  await screen.findByRole('button',{name:unsafe});
  expect(fetcher.mock.calls.some(([p])=>new URL(String(p),'http://localhost').searchParams.get('page')==='2')).toBe(true);
  await user.click(screen.getByRole('button',{name:unsafe}));await screen.findByRole('heading',{name:unsafe});
  expect(document.querySelector('img[src="x"]')).toBeNull();expect(screen.getAllByText('raw-two').length).toBe(2);
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  await user.click(screen.getByRole('button',{name:'返回会话列表'}));
  await user.type(screen.getByRole('textbox',{name:'搜索标题、Session ID 或项目名'}),'raw-one');await user.click(screen.getByRole('button',{name:'应用搜索'}));
  await waitFor(()=>expect(fetcher.mock.calls.some(([p])=>{const u=new URL(String(p),'http://localhost');return u.pathname==='/api/v1/sessions'&&u.searchParams.get('search')==='raw-one'&&u.searchParams.get('page')==='1';})).toBe(true));
  expect(screen.queryByRole('heading',{name:unsafe})).not.toBeInTheDocument();
  await user.click(screen.getByRole('button',{name:'清除全部'}));
  await waitFor(()=>expect(screen.getByRole('textbox',{name:'搜索标题、Session ID 或项目名'})).toHaveValue(''));
  // 初始范围已有新鲜缓存，清除后应回到原列表，不要求重复HTTP。
  expect(await screen.findByRole('button',{name:'第一页会话'})).toBeInTheDocument();
 });
 it('preserves selections across pages, requires explicit review, sends members and CSRF, clears selection after successful association',async()=>{
  fetcher.mockImplementation(async(path,options)=>{
   const url=new URL(String(path),'http://localhost');
   if(url.pathname==='/api/v1/devices/status')return success([]);
   if(url.pathname==='/api/v1/projects/associate'){expect(options?.headers).toHaveProperty('X-Pulse-CSRF','synthetic-csrf');return success({applied:true});}
   const page=Number(url.searchParams.get('page')??1);return success(records([project((page===1?'a':'b').repeat(64),page===1?'项目一':'项目二')],page));
  });
  render(<OperationNotifications><QueryClientProvider client={createQueryClient()}><Projects /></QueryClientProvider></OperationNotifications>);
  const user=userEvent.setup();await screen.findByRole('button',{name:'项目一'});expect(screen.getByRole('checkbox',{name:'选择本页项目'})).toBeInTheDocument();await user.click(within(screen.getByRole('button',{name:'项目一'}).closest('tr')!).getByRole('checkbox'));
  await user.click(screen.getByTitle('Next Page'));await screen.findByRole('button',{name:'项目二'});await user.click(within(screen.getByRole('button',{name:'项目二'}).closest('tr')!).getByRole('checkbox'));
  await user.click(screen.getByRole('button',{name:'关联所选项目'}));const dialog=await screen.findByRole('dialog');expect(within(dialog).getByText(/项目一/,{selector:'li'})).toBeInTheDocument();expect(within(dialog).getByText(/项目二/,{selector:'li'})).toBeInTheDocument();
  expect(fetcher.mock.calls.some(([p])=>p==='/api/v1/projects/associate')).toBe(false);
  await user.click(within(dialog).getByRole('button',{name:'确认执行'}));await waitFor(()=>expect(screen.getByText('关联所选项目').closest('button')).toBeDisabled());
  const mutation=fetcher.mock.calls.find(([p])=>p==='/api/v1/projects/associate');expect(JSON.parse(String(mutation?.[1]?.body))).toEqual({project_ids:['a'.repeat(64),'b'.repeat(64)],target_id:'a'.repeat(64)});
  expect(screen.getByText('关联所选项目').closest('button')).toBeDisabled();
 });
 it('keeps the TPS tab selected after changing the recent-turn request and preserves lifecycle cache rate',async()=>{
  fetcher.mockImplementation(async path=>{
   const url=new URL(String(path),'http://localhost');
   if(url.pathname==='/api/v1/devices/status')return success([]);
   if(url.pathname==='/api/v1/sessions/one')return success({session:{...session('one','生命周期会话'),cache_hit_rate:{basis_points:'9000',input_tokens:'1000',cached_input_tokens:'900',unit:'basis_points',basis:'lifetime_cached_input',status:'complete',reason:'',source_client_id:null,conflict:false},throughput:{average_output_milli_tps:'22355',output_tokens:'16327',active_duration_ms:'730364',included_turns:'61',excluded_turns:'0',open_turns:'0',unattributed_events:'0',status:'complete',reason:'',duration_source:'duration_ms',basis:'closed_turn_lifetime_output',average_unit:'milli_tokens_per_second',duration_unit:'milliseconds',source_client_id:null,conflict:false}},range:summary.range,trend:[],tools:[],skills:[],coverage:partialCoverage,throughput_turns:{items:[],total:'61',limit:Number(url.searchParams.get('throughput_limit')),truncated:true}});
   return success(records([session('one','生命周期会话')],1,1));
  });
  render(<OperationNotifications><QueryClientProvider client={createQueryClient()}><MemoryRouter><Sessions /></MemoryRouter></QueryClientProvider></OperationNotifications>);
  const user=userEvent.setup();await user.click(await screen.findByRole('button',{name:'生命周期会话'}));await screen.findByText('90.0%');await user.click(screen.getByRole('tab',{name:'输出 TPS'}));await user.click(screen.getByRole('combobox',{name:'最近 TPS 轮次条数'}));await user.click(await screen.findByText('最近 50 条',{selector:'.ant-select-item-option-content'}));
  await waitFor(()=>expect(fetcher.mock.calls.some(([p])=>new URL(String(p),'http://localhost').searchParams.get('throughput_limit')==='50')).toBe(true));
  await waitFor(()=>expect(screen.getByRole('tab',{name:'输出 TPS'})).toHaveAttribute('aria-selected','true'));expect(screen.getByLabelText('average-output-tps')).toHaveTextContent(/22\.36\s*TPS/);
  await user.click(screen.getByRole('tab',{name:'用量与缓存'}));expect(screen.getByText('90.0%')).toBeInTheDocument();
 });

 it('shows desktop list and inline details together, keeps selection across pagination, and resets it when the scope changes',async()=>{
  vi.spyOn(window,'matchMedia').mockImplementation(query=>({matches:query.includes('min-width: 992px'),media:query,onchange:null,addListener(){},removeListener(){},addEventListener(){},removeEventListener(){},dispatchEvent:()=>false}));
  fetcher.mockImplementation(async path=>{
   const url=new URL(String(path),'http://localhost');
   if(url.pathname.endsWith('/devices/status'))return success([]);
   if(url.pathname==='/api/v1/sessions/one')return success({session:session('one','选中会话'),range:summary.range,trend:[],tools:[],skills:[],coverage:partialCoverage});
   const page=Number(url.searchParams.get('page')??1);return success(records([session(page===1?'one':'two',page===1?'选中会话':'第二页会话')],page));
  });
  render(<OperationNotifications><QueryClientProvider client={createQueryClient()}><MemoryRouter><Sessions /></MemoryRouter></QueryClientProvider></OperationNotifications>);
  const user=userEvent.setup();await user.click(await screen.findByRole('button',{name:'选中会话'}));
  expect(await screen.findByRole('heading',{name:'选中会话'})).toBeInTheDocument();
  expect(screen.getByRole('region',{name:'会话列表'})).toBeVisible();expect(screen.getByRole('region',{name:'会话详情'})).toBeVisible();expect(document.querySelector('.ant-drawer')).toBeNull();
  await user.click(within(screen.getByRole('region',{name:'会话列表'})).getByTitle('Next Page'));await screen.findByRole('button',{name:'第二页会话'});
  expect(screen.getByRole('heading',{name:'选中会话'})).toBeInTheDocument();
  await user.type(screen.getByRole('textbox',{name:'搜索标题、Session ID 或项目名'}),'新的范围');await user.click(screen.getByRole('button',{name:'应用搜索'}));
  await waitFor(()=>expect(screen.queryByRole('heading',{name:'选中会话'})).not.toBeInTheDocument());
  vi.restoreAllMocks();
 });

 it('opens project sessions in the same detail pane and returns to the original project page and tab without a stacked overlay',async()=>{
  const id='a'.repeat(64);
  fetcher.mockImplementation(async path=>{
   const url=new URL(String(path),'http://localhost');
   if(url.pathname.endsWith('/devices/status'))return success([]);
   if(url.pathname===`/api/v1/projects/${id}`){const page=Number(url.searchParams.get('page')??1);return success({project:project(id,'项目内下钻'),sessions:records([session(page===1?'one':'two',page===1?'项目第一页':'项目第二页')],page),models:[],trend:[]});}
   if(url.pathname==='/api/v1/sessions/two')return success({session:session('two','项目第二页'),range:summary.range,trend:[],tools:[],skills:[],coverage:partialCoverage});
   return success(records([project(id,'项目内下钻')],1,1));
  });
  render(<OperationNotifications><QueryClientProvider client={createQueryClient()}><Projects /></QueryClientProvider></OperationNotifications>);
  const user=userEvent.setup();await user.click(await screen.findByRole('button',{name:'项目内下钻'}));await screen.findByRole('button',{name:'项目第一页'});
  await user.click(within(screen.getByRole('region',{name:'项目详情'})).getByTitle('Next Page'));await user.click(await screen.findByRole('button',{name:'项目第二页'}));
  await screen.findByRole('heading',{name:'项目第二页'});expect(screen.getByText('项目内下钻 → 会话详情')).toBeInTheDocument();expect(screen.queryByRole('dialog')).not.toBeInTheDocument();expect(document.querySelector('.ant-drawer')).toBeNull();
  await user.click(screen.getByRole('button',{name:'返回项目'}));expect(screen.getByRole('heading',{name:'项目内下钻'})).toBeInTheDocument();expect(screen.getByRole('button',{name:'项目第二页'})).toBeInTheDocument();expect(screen.getByRole('tab',{name:'会话贡献'})).toHaveAttribute('aria-selected','true');
  await user.click(screen.getByRole('button',{name:'返回项目列表'}));expect(screen.getByRole('region',{name:'项目列表'})).toBeVisible();
 });

 it('renders Antigravity sessions with role tags, step_metadata TPS, cache hit rate, mapped agy_local source and no tool/invocation UI',async()=>{
  const agySession:SessionRecord={
   ...session('agy-1','AGY Swarm 子任务'),
   provider:'agy',
   session_role:'swarm_worker',
   conflict:false,
   complete:true,
   sources:[{id:'src-1',client_id:'mac-1',client_name:'MacBook Pro',collected_at_ms:1790812800000,revision:3,source_kind:'agy_local',complete:true,deleted:false}],
   cache_hit_rate:{basis_points:'7500',input_tokens:'1000',cached_input_tokens:'750',unit:'basis_points',basis:'lifetime_cached_input',status:'complete',reason:'',source_client_id:'mac-1',conflict:false},
   throughput:{average_output_milli_tps:'100000',output_tokens:'200',active_duration_ms:'2000',included_turns:'1',excluded_turns:'0',open_turns:'0',unattributed_events:'0',status:'complete',reason:'',duration_source:'step_metadata',basis:'closed_turn_lifetime_output',average_unit:'milli_tokens_per_second',duration_unit:'milliseconds',source_client_id:'mac-1',conflict:false},
  };
  fetcher.mockImplementation(async path=>{
   const url=new URL(String(path),'http://localhost');
   if(url.pathname==='/api/v1/devices/status')return success([]);
   if(url.pathname==='/api/v1/sessions/agy-1')return success({session:agySession,range:summary.range,trend:[],tools:[],skills:[],coverage:partialCoverage,throughput_turns:{items:[],total:'1',limit:20,truncated:false}});
   return success(records([agySession],1,1));
  });
  render(<OperationNotifications><QueryClientProvider client={createQueryClient()}><MemoryRouter initialEntries={['/sessions?provider=agy']}><Sessions /></MemoryRouter></QueryClientProvider></OperationNotifications>);
  await screen.findByRole('button',{name:'AGY Swarm 子任务'});
  expect(screen.getByText('Swarm 成员')).toBeInTheDocument();
  expect(screen.getByText(/模型 API 公价估算/)).toBeInTheDocument();
  expect(screen.getByText('75.0%')).toBeInTheDocument();
  expect(screen.getByText(/100\.00\s*TPS/)).toBeInTheDocument();
  const user=userEvent.setup();
  await user.click(screen.getByRole('button',{name:'AGY Swarm 子任务'}));
  await screen.findByRole('heading',{name:'AGY Swarm 子任务'});
  expect(screen.queryByRole('tab',{name:/工具|技能|调用/})).not.toBeInTheDocument();
  await user.click(screen.getByRole('tab',{name:'输出 TPS'}));
  expect(await screen.findByText(/步骤级元数据计时/)).toBeInTheDocument();
  await user.click(screen.getByRole('tab',{name:'采集来源 (1)'}));
  expect(await screen.findByText(/Antigravity 本地轨迹 \/ 3/)).toBeInTheDocument();
  expect(screen.queryByText(/agy_local/)).not.toBeInTheDocument();
 });

});

it('按 Codex 来源请求会话列表并在切换平台后清除来源',async()=>{
 fetcher.mockImplementation(async path=>{
  const url=new URL(String(path),'http://localhost');
  if(url.pathname==='/api/v1/devices/status')return success([]);
  return success(records([{...session('exec','命令任务'),session_role:'exec'}],1,1));
 });
 render(<OperationNotifications><QueryClientProvider client={createQueryClient()}><MemoryRouter initialEntries={['/sessions?provider=codex&codex_role=exec']}><Sessions /></MemoryRouter></QueryClientProvider></OperationNotifications>);
 await screen.findByRole('button',{name:'命令任务'});
 const lastList=()=>fetcher.mock.calls.map(([p])=>new URL(String(p),'http://localhost')).filter(p=>p.pathname==='/api/v1/sessions').at(-1);
 expect(lastList()?.searchParams.get('codex_role')).toBe('exec');
 const user=userEvent.setup();
 await user.click(screen.getByRole('combobox',{name:'Codex 会话来源'}));
 await user.click(await screen.findByText('Fork'));
 await waitFor(()=>expect(lastList()?.searchParams.get('codex_role')).toBe('fork'));
 expect(lastList()?.searchParams.get('page')).toBe('1');
 await user.click(screen.getByRole('combobox',{name:'Provider'}));
 await user.click(await screen.findByText('全部平台'));
 await waitFor(()=>expect(lastList()?.searchParams.has('codex_role')).toBe(false));
});

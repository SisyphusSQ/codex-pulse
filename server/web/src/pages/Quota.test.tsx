import {QueryNotifications} from '../components/QueryNotifications';
import {OperationNotifications} from '../components/OperationNotifications';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClientProvider } from '@tanstack/react-query';
import { createQueryClient } from '../App';
import { api } from '../api/client';
import { quotaFixture, paceFixture } from '../test/quotaFixture';
import { paceChartOption } from '../components/QuotaViews';
import { dateTime } from '../format';
import Quota,{legacyUsageTarget} from './Quota';
import {MemoryRouter} from 'react-router-dom';

vi.mock('../components/Chart',()=>({default:({label}:{label:string})=><div role="img" aria-label={label} />}));
const fetcher=vi.fn<typeof fetch>();
const success=(data:unknown)=>new Response(JSON.stringify({code:200,data}));
beforeEach(()=>{api.setSession({client_id:'synthetic-browser',name:'测试浏览器',purpose:'admin',csrf:'synthetic-csrf',expires_at_ms:null});fetcher.mockReset();vi.stubGlobal('fetch',async (...args:Parameters<typeof fetch>)=>String(args[0]).includes('/subscription')?success({account_key:String(args[0]).split('/')[4],revision:'0',alias:null,automatic_plan:null,manual_plan:null,resolved_plan:null,date_kind:'',renewal_day:null,membership_date:null,next_date:null,day_delta:null,date_state:'unavailable',time_zone:'Asia/Shanghai',updated_at_ms:null}):fetcher(...args));});
afterEach(()=>vi.unstubAllGlobals());
function mount(){render(<OperationNotifications><QueryClientProvider client={createQueryClient()}><QueryNotifications /><MemoryRouter><Quota /></MemoryRouter></QueryClientProvider></OperationNotifications>);}
describe('quota facts and pace',()=>{
 it('loads account model details on expand and keeps missing counters unknown',async()=>{
  const quota=quotaFixture(),window=quota.windows[0];
  fetcher.mockImplementation(async path=>{
   const url=new URL(String(path),'http://localhost');
   if(url.pathname.endsWith('/devices/status'))return success([]);
   if(url.pathname.endsWith('/pace'))return success(paceFixture());
   if(url.pathname.endsWith('/model-usage')){
    expect(url.searchParams.get('window_key')).toBe(window.key);
    expect(url.searchParams.get('account_key')).toBe(window.account_key);
    return success({
     recorded_tokens:'30',window_start_at_ms:window.current.window_start_at_ms,resets_at_ms:window.current.resets_at_ms,
     models:[
      {kind:'model',model:'gpt-6.2-sol',name:'GPT-6.2 Sol',total_tokens:'20',input_tokens:'16',cached_tokens:'8',output_tokens:'3',reasoning_tokens:'1'},
      {kind:'unmatched',model:null,name:null,total_tokens:'10',input_tokens:null,cached_tokens:null,output_tokens:null,reasoning_tokens:null},
     ],
    });
   }
   return success(quota);
  });
  mount();
  const button=await screen.findByRole('button',{name:'本周期模型用量'});
  expect(fetcher.mock.calls.some(([path])=>String(path).includes('/model-usage'))).toBe(false);
  await userEvent.setup().click(button);
  expect(await screen.findByText('GPT-6.2 Sol')).toBeInTheDocument();
  const unmatched=screen.getByRole('row',{name:/明细未匹配/});
  expect(within(unmatched).getAllByLabelText('未知')).toHaveLength(4);
  expect(screen.getByRole('row',{name:/合计 30/})).toBeInTheDocument();
 });
 it('loads summary and selected pace without a source evidence entry',async()=>{
  const data=quotaFixture();data.windows[0].observation_count=41;
  fetcher.mockImplementation(async path=>String(path).includes('/devices/status')?success([]):String(path).includes('/pace')?success(paceFixture()):success(data));
  mount();await screen.findByRole('button',{name:'节奏评估说明'});
  const urls=()=>fetcher.mock.calls.map(([p])=>new URL(String(p),'http://localhost'));
  expect(urls().some(u=>u.pathname==='/api/v1/quotas/accounts')).toBe(true);
  expect(urls().some(u=>u.searchParams.get('view')==='summary')).toBe(true);
  expect(urls().filter(u=>u.pathname.endsWith('/pace')).every(u=>u.searchParams.get('window_key')===data.windows[0].key)).toBe(true);
  expect(urls().some(u=>u.searchParams.get('view')==='evidence')).toBe(false);
  expect(screen.queryByRole('tab',{name:/来源证据/})).not.toBeInTheDocument();
  expect(screen.getByText('节奏与历史')).toBeInTheDocument();
 });
 it.each(['stale','expired_unknown'])('keeps the last snapshot and forecast when polling changes freshness to %s',async freshness=>{
  const quota=quotaFixture(),pace=paceFixture();
  quota.windows[0].current={...quota.windows[0].current,used_percent:70,remaining_percent:30};
  pace.windows[0].current=quota.windows[0].current;
  pace.windows[0].forecast={state:'at_risk',method:'recent_theil_sen',exhaust_at_ms:quota.evaluated_at_ms+1800000,lead_before_reset_ms:1800000,evidence_count:4,evidence_span_ms:1800000,unknown_reason:null};
  quota.credits[0]={...quota.credits[0],observed_inventory:'3',snapshot_available_inventory:'2',snapshot_next_expires_at_ms:quota.evaluated_at_ms+60000};
  fetcher.mockImplementation(async path=>String(path).includes('/devices/status')?success([]):String(path).includes('/pace')?success(pace):success(quota));
  mount();await screen.findByText('剩余 30%');await screen.findByText('预计会在 reset 前耗尽');
  const observed=quota.windows[0].current.observed_at_ms;
  quota.evaluated_at_ms+=10*86400000;pace.evaluated_at_ms=quota.evaluated_at_ms;
  quota.windows[0].current={...quota.windows[0].current,freshness,reason:freshness,reset_remaining_ms:null};pace.windows[0].current=quota.windows[0].current;
  quota.credits[0]={...quota.credits[0],freshness:'stale',available_inventory:null,next_expires_at_ms:null};
  await userEvent.setup().click(screen.getByRole('button',{name:'刷新额度'}));
  await waitFor(()=>expect(screen.getByText(`中心读取 ${dateTime(quota.evaluated_at_ms)}`)).toBeInTheDocument());
  expect(screen.getByText('剩余 30%')).toBeInTheDocument();expect(screen.getByRole('progressbar',{name:'最后观测剩余额度'})).toBeInTheDocument();
  expect(screen.getAllByText(`最后更新 ${dateTime(observed)}`).length).toBeGreaterThan(1);
  expect(screen.getByLabelText('节奏偏差（百分点）')).toHaveTextContent('10.00');expect(screen.getByText('60%')).toBeInTheDocument();
  expect(screen.getByRole('img',{name:'观测周期、上一周期、历史中位数与理想节奏'})).toBeInTheDocument();expect(screen.getByText('预计会在 reset 前耗尽')).toBeInTheDocument();
  expect(screen.queryByText('当前未知')).not.toBeInTheDocument();expect(screen.queryByText('陈旧')).not.toBeInTheDocument();
  const credits=screen.getByRole('region',{name:'Reset Credits 库存'});
  expect(within(credits).getByText('3',{selector:'.metric-value'})).toBeInTheDocument();expect(within(credits).getByText('2',{selector:'.metric-value'})).toBeInTheDocument();
  expect(within(credits).getByText(dateTime(quota.credits[0].snapshot_next_expires_at_ms))).toBeInTheDocument();
 });
 it('keeps missing quota unknown and exposes real conflicts beside saved values',async()=>{
  const quota=quotaFixture(),pace=paceFixture();
  quota.windows[0].current={...quota.windows[0].current,used_percent:null,remaining_percent:null,observed_at_ms:null,resets_at_ms:null,freshness:'never_loaded',reason:'unavailable'};
  pace.windows[0]={...pace.windows[0],current:quota.windows[0].current,snapshot_at_ms:null,elapsed_percent:null,pace_delta_pp:null,current_points:[],forecast:{...pace.windows[0].forecast,unknown_reason:'window_unavailable'}};
  fetcher.mockImplementation(async path=>String(path).includes('/devices/status')?success([]):String(path).includes('/pace')?success(pace):success(quota));
  mount();await screen.findByText('尚无有效观测');expect(screen.queryByRole('progressbar')).not.toBeInTheDocument();expect(screen.queryByRole('img',{name:'观测周期、上一周期、历史中位数与理想节奏'})).not.toBeInTheDocument();
  quota.windows[0].current={...quota.windows[0].current,used_percent:40,remaining_percent:60,observed_at_ms:quota.evaluated_at_ms,conflict:true,reason:'source_conflict',freshness:'fresh'};
  await userEvent.setup().click(screen.getByRole('button',{name:'刷新额度'}));await screen.findByText('剩余 60%');expect(screen.getByText(/来源冲突/)).toBeInTheDocument();
 });
 it('preserves observed zero, sparse forecast and exact credits with separate reset/expiry',async()=>{
  fetcher.mockImplementation(async(path)=>String(path).includes('/devices/status')?success([]):String(path).includes('/pace')?success(paceFixture()):success(quotaFixture()));
  mount();expect((await screen.findAllByText('0%')).length).toBeGreaterThan(0);await userEvent.setup().click(await screen.findByRole('button',{name:'节奏评估说明'}));await screen.findByText('实际采样数量或跨度不足');
  await userEvent.setup().click(screen.getByText('库存到期明细'));
  expect(screen.getByText('正值代表使用快于均匀节奏')).toBeInTheDocument();expect(screen.getByLabelText('节奏偏差（百分点）')).toHaveTextContent('10.00');
  expect(screen.queryByRole('tab',{name:'Reset Credits (1)'})).not.toBeInTheDocument();expect(screen.getByText('9,007,199,254,740,993')).toBeInTheDocument();
  const credit=screen.getByText('Reset Credits').closest('.credits-section')!;expect(within(credit as HTMLElement).getByText('下一次 reset')).toBeInTheDocument();expect(within(credit as HTMLElement).getAllByText('未知').length).toBeGreaterThan(0);
 });
 it('shows expired last value without countdown, keeps original times after failed refresh, and escapes account metadata',async()=>{
  const quota=quotaFixture();quota.windows[0].current={...quota.windows[0].current,used_percent:50,remaining_percent:50,freshness:'expired_unknown',reason:'expired_unknown',reset_remaining_ms:null};quota.accounts[0].email='<img src=x onerror=alert(1)>';
  fetcher.mockImplementation(async(path)=>String(path).includes('/devices/status')?success([]):String(path).includes('/pace')?success(paceFixture()):success(quota));mount();
  await screen.findByText('剩余 50%');expect(document.querySelector('.quota-window-summary .ant-progress')).not.toBeNull();expect(screen.queryByText('当前未知')).not.toBeInTheDocument();expect(screen.queryByText('额度窗口与来源详情')).not.toBeInTheDocument();expect(document.querySelector('img[src="x"]')).toBeNull();
  fetcher.mockImplementation(async(path)=>String(path).includes('/devices/status')?success([]):new Response('',{status:503}));await userEvent.setup().click(screen.getByRole('button',{name:'刷新额度'}));
  await screen.findByText('账号额度读取失败');expect(document.querySelector('.ant-alert')).toBeNull();expect(screen.getByText('剩余 50%')).toBeInTheDocument();
 });
 it('uses raw-ID account identities even for equal emails and sends explicit account/provider/source filters',async()=>{
  fetcher.mockImplementation(async(path)=>{const u=new URL(String(path),'http://localhost');if(u.pathname.endsWith('/devices/status'))return success([{id:'machine-one',name:'合成采集机',providers:[],revoked_at_ms:null,last_received_at_ms:null}]);if(u.pathname.endsWith('/pace'))return success(paceFixture());const data=quotaFixture();if(u.searchParams.get('account_key')==='account-two'){data.accounts=data.accounts.filter(a=>a.key==='account-two');data.windows=[];data.credits=[];}return success(data);});
  mount();await screen.findAllByText('0%');const user=userEvent.setup();await user.click(screen.getByRole('combobox',{name:'额度账号'}));await user.click(await screen.findByText('Codex · same@example.invalid · raw-account-two',{selector:'.ant-select-item-option-content'}));
  await screen.findByText('当前账号暂无已收到的额度窗口。');expect(screen.getByText('当前账号暂无已收到的 Reset Credits，库存保持未知。')).toBeInTheDocument();await waitFor(()=>expect(fetcher.mock.calls.some(([p])=>new URL(String(p),'http://localhost').searchParams.get('account_key')==='account-two')).toBe(true));
  await user.click(screen.getByRole('button',{name:'筛选'}));await user.click(screen.getByRole('combobox',{name:'额度采集来源'}));await user.click(await screen.findByText('合成采集机',{selector:'.ant-select-item-option-content'}));await waitFor(()=>expect(fetcher.mock.calls.some(([p])=>new URL(String(p),'http://localhost').searchParams.get('client_id')==='machine-one')).toBe(true));
  await user.click(screen.getByRole('combobox',{name:'额度 Provider'}));await user.click(await screen.findByText('Cursor',{selector:'.ant-select-item-option-content'}));await waitFor(()=>expect(fetcher.mock.calls.some(([p])=>new URL(String(p),'http://localhost').searchParams.get('provider')==='cursor')).toBe(true));
 });
 it('keeps a descending real sample, original endpoints, and no interpolated point across collection gaps',()=>{
  const w=paceFixture().windows[0];const option=paceChartOption(w);const series=option.series as {data:{value:number[];observedAt:number}[];lineStyle:{width:number};showSymbol:boolean;connectNulls:boolean}[];
  expect(series[0].data).toHaveLength(2);expect(series[0].data.map(p=>p.value[1])).toEqual([20,30]);expect(series[0].data.map(p=>p.observedAt)).toEqual(w.current_points.map(p=>p.observed_at_ms));expect(series[0].lineStyle.width).toBe(2.5);expect(series[0].showSymbol).toBe(false);expect(series[0].connectNulls).toBe(true);
  w.current={...w.current,freshness:'stale'};expect((paceChartOption(w).series as {name:string}[]).some(s=>s.name==='观测周期')).toBe(true);
 });

 it('keeps windows, resets and credits inside one selected raw-ID account even when emails match',async()=>{
  const data=quotaFixture();data.accounts[1].plan='Plus';
  data.windows.push({...data.windows[0],key:'window-two',account_key:'account-two',current:{...data.windows[0].current,used_percent:25,remaining_percent:75}});
  data.credits.push({...data.credits[0],key:'credit-two',account_key:'account-two',observed_inventory:'3',available_inventory:'2'});
  fetcher.mockImplementation(async path=>String(path).includes('/devices/status')?success([]):String(path).includes('/pace')?success(paceFixture()):success(data));
  mount();await screen.findByText('Reset Credits');await screen.findByText('9,007,199,254,740,993');
  const user=userEvent.setup();await user.click(screen.getByRole('button',{name:'查看账号 Codex same@example.invalid raw-account-two'}));
  const detail=document.querySelector('.quota-detail') as HTMLElement;
  expect(within(detail).getByText('原始账号 ID：raw-account-two')).toBeInTheDocument();expect(within(detail).getByText('25%')).toBeInTheDocument();expect(within(detail).getByText('3',{selector:'.metric-value'})).toBeInTheDocument();expect(within(detail).queryByText('9,007,199,254,740,993')).not.toBeInTheDocument();
  await user.click(screen.getByRole('button',{name:'查看账号 Codex same@example.invalid raw-account-one'}));expect(within(document.querySelector('.quota-detail') as HTMLElement).getAllByText('0%').length).toBeGreaterThan(0);expect(screen.getByText('9,007,199,254,740,993')).toBeInTheDocument();
 });

 it('shows a credits-only account and keeps unassigned observations outside confirmed accounts',async()=>{
  const data=quotaFixture();data.windows=[];data.credits=[{...data.credits[0],account_key:'account-two',observed_inventory:'0',available_inventory:'0',snapshot_available_inventory:'0'},{...data.credits[0],key:'pending-credit',account_key:null,observed_inventory:'7',available_inventory:null,freshness:'unassigned'}];
  fetcher.mockImplementation(async path=>String(path).includes('/devices/status')?success([]):String(path).includes('/pace')?success({...paceFixture(),windows:[]}):success(data));
  mount();await screen.findByText('当前账号暂无已收到的额度窗口。');
  await userEvent.setup().click(screen.getByRole('button',{name:'刷新额度'}));
  await waitFor(()=>expect(fetcher.mock.calls.filter(([p])=>new URL(String(p),'http://localhost').searchParams.get('view')==='summary').length).toBeGreaterThan(1));
  expect(fetcher.mock.calls.some(([p])=>new URL(String(p),'http://localhost').pathname.endsWith('/pace'))).toBe(false);
  let detail=document.querySelector('.quota-detail') as HTMLElement;expect(within(detail).getByText('原始账号 ID：raw-account-two')).toBeInTheDocument();expect(within(detail).getAllByText('0',{selector:'.metric-value'})).toHaveLength(2);expect(within(detail).queryByText('7',{selector:'.metric-value'})).not.toBeInTheDocument();
  expect(screen.queryByRole('button',{name:'查看待关联观测'})).not.toBeInTheDocument();
  expect(screen.queryByText('7',{selector:'.metric-value'})).not.toBeInTheDocument();
 });
});

it('preserves provider, model and version parameters when migrating the legacy usage link',()=>{
 expect(legacyUsageTarget(new URLSearchParams('view=usage&provider=codex&model=gpt-6.1-sol&version=old'))).toBe('/usage/models?provider=codex&model=gpt-6.1-sol&version=old');
});
it('hides Pro monthly and short windows and shows missing Plus slots as unavailable',async()=>{
 const data=quotaFixture();data.accounts[1].plan='Plus';data.windows.push({...data.windows[0],key:'old-month',window_minutes:43200},{...data.windows[0],key:'old-short',window_minutes:300});
 fetcher.mockImplementation(async path=>String(path).includes('/devices/status')?success([]):String(path).includes('/pace')?success(paceFixture()):success(data));mount();
 expect(await screen.findByRole('button',{name:'codex · 7 天'})).toBeInTheDocument();expect(screen.queryByRole('button',{name:'codex · 30 天'})).not.toBeInTheDocument();expect(screen.queryByRole('button',{name:'codex · 5 小时'})).not.toBeInTheDocument();
 await userEvent.setup().click(screen.getByRole('button',{name:/查看账号 .*raw-account-two/}));expect(screen.getAllByText('未取得')).toHaveLength(2);expect(screen.getByText('5 小时')).toBeInTheDocument();expect(screen.getByText('7 天')).toBeInTheDocument();
});

it.each([["0","0"],["12345678","1234.6万"],["1234567890","12.3亿"],[null,"—"]])('shows account weekly recorded tokens %s with zero/unknown distinct',async(value,display)=>{
 const data=quotaFixture();data.windows[0].recorded_tokens=value;
 fetcher.mockImplementation(async path=>String(path).includes('/devices/status')?success([]):String(path).includes('/pace')?success(paceFixture()):success(data));mount();
 const label=await screen.findByText('本周期已记录 Token：');expect(label.parentElement).toHaveTextContent(String(display));
});

 it('selects a paid-credit-only account without requiring quota or reset facts',async()=>{
  const data=quotaFixture();data.windows=[];data.credits=[];
  data.paid_credits=[{account_key:'account-two',credit:{limitId:'codex',state:'known',balance:'0',hasCredits:false,unlimited:false,observedAtMs:data.evaluated_at_ms,freshness:'fresh',checkedAtMs:data.evaluated_at_ms,consumptionState:'source_unavailable',history:[]}}];
  fetcher.mockImplementation(async path=>String(path).includes('/devices/status')?success([]):String(path).includes('/pace')?success({...paceFixture(),windows:[]}):success(data));mount();
  expect(await screen.findByLabelText('Credits 余额与消耗')).toBeInTheDocument();
  const detail=document.querySelector('.quota-detail') as HTMLElement;
  expect(within(detail).getByText('原始账号 ID：raw-account-two')).toBeInTheDocument();
  expect(within(detail).getByText('0',{selector:'.metric-value'})).toBeInTheDocument();
  expect(within(detail).getByText('官方暂未提供实际消耗统计，余额变化不等于实际扣费。')).toBeInTheDocument();
 });

 it('renders AGY 4-pool dual-window cards, stale/expired boundaries, multi-device evidence, pace pool switcher and hides Codex credits',async()=>{
  const now=1795680000000;
  const agyAccount={key:'agy-acct-1',provider:'agy',raw_id:'a1b2c3d4e5f60000'.repeat(4),email:null,plan:'Google AI Ultra 20×',collected_at_ms:now-60000};
  const makeWindow=(limitId:string,windowKind:'primary'|'secondary',remaining:number|null,freshness:string,resetRemaining:number|null,obsCount=1)=>({
   key:`win:${limitId}:${windowKind}`,
   provider:'agy',
   account_key:agyAccount.key,
   identity_state:'confirmed',
   limit_id:limitId,
   window_kind:windowKind,
   window_minutes:windowKind==='primary'?300:10080,
   current:{
    used_percent:remaining==null?null:100-remaining,
    remaining_percent:remaining,
    window_start_at_ms:now-7200000,
    resets_at_ms:freshness==='expired_unknown'?now-120000:now+3600000,
    reset_remaining_ms:resetRemaining,
    snapshot_reset_remaining_ms:resetRemaining,
    observed_at_ms:now-180000,
    freshness,
    conflict:false,
    reason:freshness==='fresh'?'trusted':freshness,
    selected_observation_id:'obs-1',
    selected_client_id:'mac-studio',
    source:'agy_ls_rpc',
   },
   cycles:[],
   observations:Array.from({length:obsCount},(_,idx)=>({
    id:`obs-${idx}`,
    client_id:idx===0?'mac-studio':'win-desktop',
    client_name:idx===0?'Mac Studio':'Win 台式机',
    observed_at_ms:now-180000-idx*60000,
    received_at_ms:now-170000-idx*60000,
    used_percent:remaining==null?null:100-remaining,
    resets_at_ms:now+3600000,
    window_start_at_ms:now-7200000,
    source:'agy_ls_rpc',
    validity:'accepted',
    history_origin:'confirmed',
    disposition:idx===0?'selected':'superseded',
    reason:null,
    cycle_id:'cycle-1',
    canonical_reset_at_ms:now+3600000,
   })),
   coverage:'observed_only',
  });
  const agyWindows=[
   makeWindow('agy.gemini','primary',60,'fresh',3600000,2),
   makeWindow('agy.gemini','secondary',82,'suspicious',86400000,1),
   makeWindow('agy.argon','primary',45,'stale',null,1),
   makeWindow('agy.argon','secondary',70,'suspicious',86400000,1),
   makeWindow('agy.carbon','primary',20,'expired_unknown',null,1),
   makeWindow('agy.carbon','secondary',55,'suspicious',86400000,1),
   makeWindow('agy.claude_gpt','primary',90,'fresh',3600000,1),
   makeWindow('agy.claude_gpt','secondary',88,'fresh',86400000,1),
  ];
  agyWindows[1].current.reason='reset_regression';
  const agyQuota={
   evaluated_at_ms:now,
   rule_version:'center-v1',
   accounts:[agyAccount],
   windows:agyWindows,
   credits:[],
   paid_credits:[{account_key:agyAccount.key,credit:{limitId:'codex',state:'known',balance:'99',hasCredits:true,unlimited:false,observedAtMs:now,checkedAtMs:now,freshness:'fresh',consumptionState:'source_unavailable',history:[]}}],
   coverage:'observed_only',
  };
  const makePace=(winKey:string)=>{
   const base=paceFixture().windows[0];
   const w=agyWindows.find(item=>item.key===winKey)??agyWindows[0];
   return {
    evaluated_at_ms:now,
    rule_version:'center-v1',
    accounts:[agyAccount],
    windows:[{...base,key:w.key,provider:'agy',account_key:agyAccount.key,limit_id:w.limit_id,window_kind:w.window_kind,window_minutes:w.window_minutes,current:w.current}],
    coverage:'observed_only',
   };
  };
  fetcher.mockImplementation(async path=>{
   const u=new URL(String(path),'http://localhost');
   if(u.pathname.endsWith('/devices/status'))return success([{id:'mac-studio',name:'Mac Studio',revoked_at_ms:null,last_received_at_ms:now,providers:[]}]);
   if(u.pathname.endsWith('/pace'))return success(makePace(u.searchParams.get('window_key')??agyWindows[0].key));
   return success(agyQuota);
  });
  mount();
  await screen.findByText('Gemini · 5h 节奏评估');
  const detail=document.querySelector('.quota-detail') as HTMLElement;
  expect(within(detail).getByText('Google AI Ultra 20×')).toBeInTheDocument();
  expect(within(detail).getByText('Gemini',{selector:'.agy-pool-header strong'})).toBeInTheDocument();
  expect(within(detail).getByText('Gemini 4 Argon',{selector:'.agy-pool-header strong'})).toBeInTheDocument();
  expect(within(detail).getByText('Gemini 4 Carbon',{selector:'.agy-pool-header strong'})).toBeInTheDocument();
  expect(within(detail).getByText('Claude & GPT',{selector:'.agy-pool-header strong'})).toBeInTheDocument();
  // Zero raw AGY pool or source keys leak into UI
  expect(detail.textContent).not.toContain('agy.gemini');
  expect(detail.textContent).not.toContain('agy.argon');
  expect(detail.textContent).not.toContain('agy.carbon');
  expect(detail.textContent).not.toContain('agy.claude_gpt');
  expect(detail.textContent).not.toContain('agy_ls_rpc');
  expect(within(detail).getAllByText('Antigravity 本机 LS RPC').length).toBeGreaterThan(0);
  // Multi-device evidence preserved without summing
  expect(within(detail).getByText(/剩余 60%/)).toBeInTheDocument();
  expect(within(detail).getByText(/多机证据 2 台/)).toBeInTheDocument();
  expect(within(detail).getAllByText(/采集设备 Mac Studio/).length).toBeGreaterThan(0);
  expect(within(detail).getByText(/重置时间提前/)).toBeInTheDocument();
  for(const value of [82,70,55]){
   const slot=within(detail).getByText('剩余 '+value+'%').closest('.agy-pool-window') as HTMLElement;
   expect(within(slot).getByText('观测异常')).toBeInTheDocument();
   expect(slot).toHaveTextContent(/保留上次有效额度/);
   expect(slot).not.toHaveTextContent(/未知|距重置/);
  }
  // Stale last-known badges & expired -- boundary
  expect(within(detail).getByText('last-known')).toBeInTheDocument();
  expect(within(detail).getByText('陈旧')).toBeInTheDocument();
  const carbonCard=within(detail).getByText('Gemini 4 Carbon',{selector:'.agy-pool-header strong'}).closest('.agy-pool-card') as HTMLElement;
  expect(within(carbonCard).getByText('已过期')).toBeInTheDocument();
  expect(within(carbonCard).getByText('--')).toBeInTheDocument();
  expect(within(carbonCard).getByText(/上次剩余 20%/)).toBeInTheDocument();
  // Codex-only Reset Credits & Paid Credits are hidden for AGY
  expect(screen.queryByText(/Reset Credits/)).not.toBeInTheDocument();
  expect(screen.queryByLabelText('Credits 余额与消耗')).not.toBeInTheDocument();
  // Switch pool on the pace chart
  const user=userEvent.setup();
  const poolSwitcher=within(detail).getByLabelText('切换配额池');
  await user.click(within(poolSwitcher).getByText('Claude & GPT'));
  await screen.findByText('Claude & GPT · 5h 节奏评估');
  expect(fetcher.mock.calls.some(([p])=>new URL(String(p),'http://localhost').searchParams.get('window_key')==='win:agy.claude_gpt:primary')).toBe(true);
  // Switch window to weekly (周)
  const windowSwitcher=within(detail).getByLabelText('切换配额窗口');
  await user.click(within(windowSwitcher).getByText('周'));
  await screen.findByText('Claude & GPT · 周 节奏评估');
  expect(fetcher.mock.calls.some(([p])=>new URL(String(p),'http://localhost').searchParams.get('window_key')==='win:agy.claude_gpt:secondary')).toBe(true);
 });

 it('loads AGY account model usage on expand, shows recorded tokens, and updates on window switch',async()=>{
  const now=1795680000000;
  const agyAccount={key:'agy-acct-model',provider:'agy',raw_id:'b2c3d4e5f6a10000'.repeat(4),email:null,plan:'Google AI Ultra 20×',collected_at_ms:now-60000};
  const win5h={
   key:'win:agy.gemini:primary',provider:'agy',account_key:agyAccount.key,identity_state:'confirmed',
   limit_id:'agy.gemini',window_kind:'primary',window_minutes:300,recorded_tokens:'2050',distinct_clients:3,
   current:{used_percent:40,remaining_percent:60,window_start_at_ms:now-7200000,resets_at_ms:now+3600000,reset_remaining_ms:3600000,snapshot_reset_remaining_ms:3600000,observed_at_ms:now-60000,freshness:'fresh',conflict:false,reason:'trusted',selected_observation_id:'obs-1',selected_client_id:'mac-studio',source:'agy_ls_rpc'},
   cycles:[],observations:[],coverage:'observed_only',
  };
  const winWeekly={
   ...win5h,key:'win:agy.gemini:secondary',window_kind:'secondary',window_minutes:10080,recorded_tokens:'3250',
   current:{...win5h.current,window_start_at_ms:now-3*86400000,resets_at_ms:now+4*86400000},
  };
  const agyQuota={evaluated_at_ms:now,rule_version:'center-v1',accounts:[agyAccount],windows:[win5h,winWeekly],credits:[],coverage:'observed_only'};
  fetcher.mockImplementation(async path=>{
   const u=new URL(String(path),'http://localhost');
   if(u.pathname.endsWith('/devices/status'))return success([]);
   if(u.pathname.endsWith('/pace'))return success({...paceFixture(),accounts:[agyAccount],windows:[{...paceFixture().windows[0],key:u.searchParams.get('window_key')??win5h.key,provider:'agy',account_key:agyAccount.key,limit_id:'agy.gemini'}]});
   if(u.pathname.endsWith('/model-usage')){
    expect(u.searchParams.get('provider')).toBe('agy');
    expect(u.searchParams.get('account_key')).toBe(agyAccount.key);
    const isWeekly=u.searchParams.get('window_key')===winWeekly.key;
    return success({
     evaluated_at_ms:now,
     window_start_at_ms:isWeekly?winWeekly.current.window_start_at_ms:win5h.current.window_start_at_ms,
     resets_at_ms:isWeekly?winWeekly.current.resets_at_ms:win5h.current.resets_at_ms,
     recorded_tokens:isWeekly?'3250':'2050',
     models:isWeekly?[
      {kind:'model',model:'gemini-4-carbon-high',name:'Gemini 4 Carbon (High)',total_tokens:'2800',input_tokens:'2500',cached_tokens:'900',output_tokens:'300',reasoning_tokens:'90'},
      {kind:'model',model:'claude-opus-5-5-high',name:'Claude Opus 5.5 (High)',total_tokens:'450',input_tokens:'400',cached_tokens:'100',output_tokens:'50',reasoning_tokens:null},
     ]:[
      {kind:'model',model:'gemini-4-carbon-high',name:'Gemini 4 Carbon (High)',total_tokens:'1600',input_tokens:'1500',cached_tokens:'500',output_tokens:'100',reasoning_tokens:'40'},
      {kind:'model',model:'claude-opus-5-5-high',name:'Claude Opus 5.5 (High)',total_tokens:'450',input_tokens:'400',cached_tokens:'100',output_tokens:'50',reasoning_tokens:null},
     ],
    });
   }
   return success(agyQuota);
  });
  mount();
  expect(await screen.findByText('2,050')).toBeInTheDocument();
  expect(screen.getByText('3,250')).toBeInTheDocument();
  // view=summary 清空 observations 后仍可凭服务端 distinct_clients 点亮多机证据。
  expect(screen.getAllByText(/多机证据 3 台/).length).toBeGreaterThan(0);
  // Collapsed by default: no /model-usage request until expanded.
  expect(fetcher.mock.calls.some(([p])=>String(p).includes('/model-usage'))).toBe(false);
  const user=userEvent.setup();
  await user.click(screen.getByRole('button',{name:'本周期模型用量'}));
  expect(await screen.findByText('Gemini 4 Carbon (High)')).toBeInTheDocument();
  expect(screen.getByText('Claude Opus 5.5 (High)')).toBeInTheDocument();
  expect(screen.getByText('缓存输入已包含在输入 Token 中，推理 Token 已包含在输出 Token 中。')).toBeInTheDocument();
  expect(screen.getByRole('row',{name:/合计 2,050/})).toBeInTheDocument();
  // Switch AGY window to 周: refreshes model usage for weekly window.
  await user.click(screen.getByRole('button',{name:'Gemini · 周'}));
  expect(await screen.findByRole('row',{name:/合计 3,250/})).toBeInTheDocument();
 });

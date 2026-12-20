import {afterEach,beforeEach,expect,it,vi} from 'vitest';
import userEvent from '@testing-library/user-event';
import {fireEvent,render,screen,waitFor,within} from '@testing-library/react';
import {QueryClientProvider} from '@tanstack/react-query';
import {MemoryRouter,useLocation} from 'react-router-dom';
import {createQueryClient} from '../App';
import {api} from '../api/client';
import {summaryFixture} from '../test/statisticsFixture';
import type {Usage as UsageValue} from '../api/usage';
import Usage,{usageChartOption} from './Usage';
vi.mock('../components/Chart',()=>({default:()=> <div aria-label="合成趋势" />}));
const fetcher=vi.fn<typeof fetch>();
beforeEach(()=>{api.setSession({client_id:'test',name:'测试',purpose:'admin',csrf:'synthetic',expires_at_ms:null});fetcher.mockReset();vi.stubGlobal('fetch',fetcher);});afterEach(()=>vi.unstubAllGlobals());
function data():UsageValue{const s=summaryFixture();return {range:s.range,scope:s.scope,totals:{...s.totals,reported_charge_micro_usd:'5000000',reported_charge_status:'partial'},coverage:s.coverage,providers:s.providers,cache_hit_rate:{basis_points:'5000',input_tokens:'1000',cached_input_tokens:'500',unit:'basis_points',basis:'range_cached_input',status:'complete',reason:'',source_client_id:null,conflict:false},models:[{provider:'codex',model:'gpt-6.1-sol',totals:s.totals}],model_days:[{provider:'codex',model:'gpt-6.1-sol',date:'2026-10-01',totals:s.totals}],trend:s.trend,cursor_pools:[],model_cost_rounding_delta_micro_usd:'0',trend_cost_rounding_delta_micro_usd:'0'};}
it('shows estimated and reported separately, with full raw model filter',async()=>{
 fetcher.mockImplementation(async url=>new Response(JSON.stringify({code:200,data:String(url).includes('/devices/status')?[]:data()})));
 render(<QueryClientProvider client={createQueryClient()}><MemoryRouter initialEntries={['/quota?view=usage&provider=codex&model=gpt-6.1-sol']}><Usage /></MemoryRouter></QueryClientProvider>);
 await screen.findByText('API 折算成本');expect(screen.getByText('50.0%')).toBeInTheDocument();expect(screen.getByText('已知上报金额小计 · 与估算分开展示')).toBeInTheDocument();expect(screen.getAllByText('$123.46').length).toBeGreaterThan(0);expect(screen.getAllByText('$5.00').length).toBeGreaterThan(0);expect(fetcher.mock.calls.some(([u])=>String(u).includes('model=gpt-6.1-sol'))).toBe(true);expect(screen.getByText('缓存写入 Token')).toBeInTheDocument();
});
it('finds Astra by label and slug while preserving the raw usage and historical pricing keys',async()=>{
 const value=data(),model='gpt-6.3-astra',version='openai-api-2026-12-11';
 const totals={...value.totals,pricing_versions:[version]};
 value.models.push({provider:'codex',model,totals});
 value.model_days.push({provider:'codex',model,date:value.trend[0].date,totals});
 const chart=usageChartOption(value,'cost',['codex:'+model]);
 expect(chart.series).toMatchObject([{id:'codex:gpt-6.3-astra',name:'Codex · GPT-6.3 Astra'}]);
 fetcher.mockImplementation(async url=>new Response(JSON.stringify({code:200,data:String(url).includes('/devices/status')?[]:value})));
 render(<QueryClientProvider client={createQueryClient()}><MemoryRouter initialEntries={['/usage/models?provider=codex']}><Usage /></MemoryRouter></QueryClientProvider>);
 await screen.findByRole('row',{name:/GPT-6\.3 Astra/});
 const user=userEvent.setup(),filter=screen.getByRole('combobox',{name:'用量模型'});
 await user.click(filter);
 for(const query of ['6.3 Astra','gpt-6.3-astra']){
  fireEvent.change(filter,{target:{value:query}});
  expect(await screen.findByRole('option',{name:'GPT-6.3 Astra'})).toBeInTheDocument();
  expect(screen.queryByRole('option',{name:'GPT-6.1 Sol'})).not.toBeInTheDocument();
 }
 await user.click(screen.getByTitle('GPT-6.3 Astra'));
 await waitFor(()=>expect(fetcher.mock.calls.some(([u])=>String(u).includes('model=gpt-6.3-astra'))).toBe(true));
 const row=await screen.findByRole('row',{name:/GPT-6\.3 Astra/});
 await user.click(within(row).getByRole('button',{name:/展开行|Expand row/}));
 expect(screen.getByRole('link',{name:'查看 '+version})).toHaveAttribute('href','/pricing?provider=codex&model=gpt-6.3-astra&version='+version);
});

it('restores the OpenCode date and device deep link without a pricing claim',async()=>{
 const value=data();value.totals={...value.totals,total_tokens:'90093',cost_micro_usd:null,reported_charge_micro_usd:null,cost_status:'unknown'};
 fetcher.mockImplementation(async url=>new Response(JSON.stringify({code:200,data:String(url).includes('/devices/status')?[]:value})));
 render(<QueryClientProvider client={createQueryClient()}><MemoryRouter initialEntries={['/usage/models?provider=opencode&client_id=collector-1&start_date=2026-12-01&end_date_exclusive=2026-12-09&time_zone=Asia%2FShanghai']}><Usage /></MemoryRouter></QueryClientProvider>);
 expect(await screen.findByText('未计价')).toBeInTheDocument();
 expect(screen.queryByText(/按历史费率计算/)).not.toBeInTheDocument();
 const request=fetcher.mock.calls.map(([url])=>new URL(String(url),'http://localhost')).find(url=>url.pathname.endsWith('/statistics/usage'))!;
 expect(Object.fromEntries(request.searchParams)).toMatchObject({provider:'opencode',client_id:'collector-1',start_date:'2026-12-01',end_date_exclusive:'2026-12-09',time_zone:'Asia/Shanghai'});
});
it('leaves unknown model day buckets empty',()=>{const d=data();d.trend.push({...d.trend[0],date:'2026-10-02'});const o=usageChartOption(d,'cost',['codex:gpt-6.1-sol']);const series=o.series as {data:(number|null)[];type:string;stack?:string}[];expect(series[0].data).toEqual([123.456789,null]);expect(series[0].type).toBe('bar');expect(series[0].stack).toBeUndefined();});

it('stacks model bars while retaining zero, missing and partial costs',()=>{const d=data();d.models.push({...d.models[0],model:'other'});d.model_days.push({provider:'codex',model:'other',date:'2026-10-01',totals:{...d.totals,cost_micro_usd:'0'}});d.trend.push({...d.trend[0],date:'2026-10-02'});const o=usageChartOption(d,'cost',['codex:gpt-6.1-sol','codex:other']);const series=o.series as {type:string;stack:string;data:(number|null)[]}[];expect(series.every(s=>s.type==='bar'&&s.stack==='models')).toBe(true);expect(series[1].data).toEqual([0,null]);const tooltip=o.tooltip as {formatter(p:unknown):string};expect(tooltip.formatter([{seriesId:'codex:gpt-6.1-sol',seriesName:'Codex · GPT-6.1 Sol',dataIndex:0,value:123.456789}])).toContain('已知小计');});

it('uses zeros only for absent overview model buckets while retaining unpriced records',()=>{
 const d=data();d.trend.push({...d.trend[0],date:'2026-10-02'},{...d.trend[0],date:'2026-10-03'});
 d.model_days.push({...d.model_days[0],date:'2026-10-03',totals:{...d.totals,cost_micro_usd:null}});
 const o=usageChartOption(d,'cost',['codex:gpt-6.1-sol'],true);
 expect((o.series as {data:(number|null)[]}[])[0].data).toEqual([123.456789,0,null]);
 const tooltip=o.tooltip as {formatter(p:unknown):string};
 expect(tooltip.formatter([{seriesId:'codex:gpt-6.1-sol',seriesName:'Codex · GPT-6.1 Sol',dataIndex:1,value:0}])).toContain('$0.00');
 expect(tooltip.formatter([{seriesId:'codex:gpt-6.1-sol',seriesName:'Codex · GPT-6.1 Sol',dataIndex:2,value:null}])).toContain('—');
 expect(d.model_days).toHaveLength(2);expect(d.model_days[1].totals.cost_micro_usd).toBeNull();
});

it('labels DSH mixed provider pricing as API reference estimates',async()=>{
 const value=data();value.models=[{provider:'dsh',model:'gpt-6.1-sol',totals:value.totals}];
 fetcher.mockImplementation(async url=>new Response(JSON.stringify({code:200,data:String(url).includes('/devices/status')?[]:value})));
 render(<QueryClientProvider client={createQueryClient()}><MemoryRouter initialEntries={['/usage/models?provider=dsh']}><Usage /></MemoryRouter></QueryClientProvider>);
 expect(await screen.findByText('模型 API 公价估算')).toBeInTheDocument();expect(screen.queryByText('DeepSeek 峰谷价估算')).not.toBeInTheDocument();
});

it('supports Antigravity usage filter, labels API reference estimate clearly and displays cache hit rate',async()=>{
 const value=data();
 value.totals={...value.totals,reported_charge_micro_usd:null,reported_charge_status:'unknown',pricing_versions:['agy-api-2026-11-25:phase1']};
 value.cache_hit_rate={basis_points:'7500',input_tokens:'1000',cached_input_tokens:'750',unit:'basis_points',basis:'range_cached_input',status:'complete',reason:'',source_client_id:null,conflict:false};
 value.models=[{provider:'agy',model:'gemini-4-carbon',totals:value.totals,cache_hit_rate:value.cache_hit_rate}];
 value.model_days=[{provider:'agy',model:'gemini-4-carbon',date:'2026-10-01',totals:value.totals}];
 fetcher.mockImplementation(async url=>new Response(JSON.stringify({code:200,data:String(url).includes('/devices/status')?[]:value})));
 render(<QueryClientProvider client={createQueryClient()}><MemoryRouter initialEntries={['/usage/models?provider=agy']}><Usage /></MemoryRouter></QueryClientProvider>);
 expect(await screen.findByText('模型 API 公价估算')).toBeInTheDocument();
 expect(screen.getByText(/模型 API 公价估算，非订阅实际扣费/)).toBeInTheDocument();
 expect(screen.getByText('Antigravity 仅提供模型 API 公价估算，无平台扣费账单')).toBeInTheDocument();
 expect(screen.getAllByText('75.0%').length).toBeGreaterThan(0);
 expect(screen.getAllByText('Antigravity').length).toBeGreaterThan(0);
 expect(fetcher.mock.calls.some(([u])=>new URL(String(u),'http://localhost').searchParams.get('provider')==='agy')).toBe(true);
});

it('keeps the Helium family selectable when only tiers have usage',async()=>{
 function Selection(){return <output>{new URLSearchParams(useLocation().search).get('model')}</output>;}
 const value=data();
 value.models=[{provider:'agy',model:'gemini-helium-high',totals:value.totals}];
 value.model_days=[];
 fetcher.mockImplementation(async url=>new Response(JSON.stringify({code:200,data:String(url).includes('/devices/status')?[]:value})));
 render(<QueryClientProvider client={createQueryClient()}><MemoryRouter initialEntries={['/usage/models?provider=agy&model=gemini-helium']}><Selection/><Usage /></MemoryRouter></QueryClientProvider>);
 await screen.findByRole('row',{name:/Gemini Helium \(High\)/});
 const user=userEvent.setup(),filter=screen.getByRole('combobox',{name:'用量模型'});
 const selected=screen.getByText('gemini-helium',{selector:'output'});
 for(const [label,id] of [['Gemini Helium (High)','gemini-helium-high'],['Gemini Helium','gemini-helium']]){
  await user.click(filter);
  await user.click(await screen.findByTitle(label));
  await waitFor(()=>expect(selected.textContent).toBe(id));
 }
});

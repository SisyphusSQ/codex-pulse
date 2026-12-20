import {afterEach,beforeEach,expect,it,vi} from 'vitest';
import {fireEvent,render,screen,within,waitFor} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {MemoryRouter} from 'react-router-dom';
import {QueryClientProvider} from '@tanstack/react-query';
import {createQueryClient} from '../App';
import {api} from '../api/client';
import {referenceAmount,sourceLink} from '../api/catalog';
import Pricing from './Pricing';
import {summaryFixture} from '../test/statisticsFixture';
import publicPlans from '../../../internal/service/catalog_srv/plans-20261002.json';
import agyPlans from '../../../internal/service/catalog_srv/plans-20261126.json';
beforeEach(()=>api.setSession({client_id:'test',name:'测试',purpose:'admin',csrf:'synthetic',expires_at_ms:null}));afterEach(()=>vi.unstubAllGlobals());
it('retains observed unpriced models and escapes model names',async()=>{
 const row={key:'one',provider:'codex',model:'<img src=x onerror=alert(1)>',mode:'已观测 · 参考价未知',currency:'USD',unit:'未知',input_price:null,cached_price:null,cache_write_price:null,output_price:null,version:'',source_url:'javascript:alert(1)',verified_at_ms:0,effective_from_ms:null,evidence:'observed',notes:'未定价'};
 vi.stubGlobal('fetch',async()=>new Response(JSON.stringify({code:200,data:{version:'test',models:[row],plans:[]}})));
 render(<QueryClientProvider client={createQueryClient()}><MemoryRouter><Pricing /></MemoryRouter></QueryClientProvider>);await screen.findByText(row.model);expect(document.querySelector('img[src="x"]')).toBeNull();expect(screen.getAllByText('未公开')).toHaveLength(3);expect(screen.getByRole('link',{name:'查看用量'})).toHaveAttribute('href',expect.stringContaining('/usage/models?provider=codex'));
});
it('formats rates without treating tiny positive amounts as free and restricts source links',()=>{expect(referenceAmount('0.002')).toBe('<$0.01');expect(referenceAmount('0.075')).toBe('$0.08');expect(referenceAmount(null)).toBe('未公开');expect(sourceLink('https://cursor.com/docs/models-and-pricing')).toBeTruthy();expect(sourceLink('https://cursor.com.evil.invalid')).toBeUndefined();expect(sourceLink('javascript:alert(1)')).toBeUndefined();});

it('keeps release order instead of promoting used old models and preserves filters and release evidence',async()=>{
 const base={provider:'codex',mode:'Standard',currency:'USD',unit:'1M tokens',input_price:'2',cached_price:null,cache_write_price:null,output_price:'10',version:'reference',source_url:'https://developers.openai.com/api/docs/pricing',verified_at_ms:Date.UTC(2026,9,2),effective_from_ms:Date.UTC(2026,9,2),evidence:'current',notes:''};
 const summary=summaryFixture(),usage={range:summary.range,scope:summary.scope,totals:summary.totals,coverage:summary.coverage,models:[{provider:'codex',model:'gpt-4.1',totals:summary.totals}],model_days:[],trend:[],providers:[],cursor_pools:[],model_cost_rounding_delta_micro_usd:'0',trend_cost_rounding_delta_micro_usd:'0'};
 const models=[{...base,key:'new',model:'gpt-6.1-sol',released_at_ms:Date.UTC(2026,8,29),release_source_url:'https://developers.openai.com/api/docs/changelog'},{...base,key:'old',model:'gpt-4.1',released_at_ms:Date.UTC(2025,3,14),release_source_url:'https://www.anthropic.com/claude-sonnet-5-5'},{...base,key:'unknown',model:'b-unknown',evidence:'observed',released_at_ms:null,release_source_url:''}];
 vi.stubGlobal('fetch',async(path:RequestInfo|URL)=>new Response(JSON.stringify({code:200,data:String(path).includes('/statistics/usage')?usage:{version:'test',models,plans:[]}})));
 render(<QueryClientProvider client={createQueryClient()}><MemoryRouter><Pricing /></MemoryRouter></QueryClientProvider>);
 await screen.findByText('GPT-6.1 Sol');await waitFor(()=>expect(screen.queryByText('已使用模型读取失败，目录仍可查，无法确认使用情况')).not.toBeInTheDocument());
 const rows=screen.getAllByRole('row');expect(rows.slice(1).map(row=>within(row).getByRole('link',{name:'查看用量'}).getAttribute('href'))).toEqual(models.map(r=>`/usage/models?provider=codex&model=${r.model}`));
 expect(screen.getByRole('columnheader',{name:'发布时间'})).toBeInTheDocument();expect(screen.getByText('2026-09-29')).toBeInTheDocument();expect(screen.getByText('2025-04-14')).toBeInTheDocument();
 await userEvent.setup().click(within(rows[1]).getByRole('button',{name:/展开行|Expand row/}));expect(await screen.findByRole('link',{name:'发布说明'})).toHaveAttribute('href','https://developers.openai.com/api/docs/changelog');expect(screen.getByText('核对日期')).toBeInTheDocument();
 await userEvent.setup().click(screen.getByText('近30天已使用'));await screen.findByText('gpt-4.1');expect(screen.queryByText('GPT-6.1 Sol')).not.toBeInTheDocument();
});

it('groups modes around the standard rate, hides irrelevant API rows and keeps exact used-model links',async()=>{
 const base={provider:'codex',model:'gpt-6.1-sol',mode:'Standard · 短上下文',currency:'USD',unit:'1M tokens',input_price:'2',cached_price:'0.1',cache_write_price:'2.5',output_price:'10',version:'reference',source_url:'https://developers.openai.com/api/docs/pricing',verified_at_ms:Date.UTC(2026,9,2),effective_from_ms:null,evidence:'current',notes:''};
 const models=[{...base,key:'fast',mode:'Fast · 短上下文',input_price:'4'},{...base,key:'batch',mode:'Batch · 短上下文',input_price:'1'},{...base,key:'standard'},{...base,key:'long',mode:'Standard · 长上下文',input_price:'4'},{...base,key:'credits',model:'GPT-6.1 Sol',mode:'Standard · Codex Credits',currency:'credits',input_price:'2'},{...base,key:'embedding',model:'text-embedding-3-small',mode:'Embedding'},{...base,key:'old',model:'gpt-3.5-turbo'},{...base,key:'cursor-base',provider:'cursor',model:'Composer 2.5',mode:'文档价目'},{...base,key:'cursor-fast',provider:'cursor',model:'Composer 2.5 (Fast)',mode:'文档价目',input_price:'4'}];
 const summary=summaryFixture(),usage={range:summary.range,scope:summary.scope,totals:summary.totals,coverage:summary.coverage,models:[{provider:'cursor',model:'Composer 2.5 (Fast)',totals:summary.totals}],model_days:[],trend:[],providers:[],cursor_pools:[],model_cost_rounding_delta_micro_usd:'0',trend_cost_rounding_delta_micro_usd:'0'};
 vi.stubGlobal('fetch',async(path:RequestInfo|URL)=>new Response(JSON.stringify({code:200,data:String(path).includes('/statistics/usage')?usage:{version:'test',models,plans:[]}})));
 render(<QueryClientProvider client={createQueryClient()}><MemoryRouter><Pricing /></MemoryRouter></QueryClientProvider>);
 await screen.findByText('GPT-6.1 Sol');const row=screen.getByRole('row',{name:/GPT-6\.1 Sol Standard/});expect(within(row).getByText('$2.00')).toBeInTheDocument();expect(screen.getAllByRole('link',{name:'查看用量'})).toHaveLength(2);expect(screen.queryByText('text-embedding-3-small')).not.toBeInTheDocument();expect(screen.queryByText('gpt-3.5-turbo')).not.toBeInTheDocument();expect(screen.queryByText('Batch · 短上下文')).not.toBeInTheDocument();
 const user=userEvent.setup();await user.click(within(row).getByRole('button',{name:/展开行|Expand row/}));await user.click(screen.getByRole('button',{name:'其他计费条件（3）'}));expect(screen.getByText('Fast · 短上下文')).toBeInTheDocument();expect(screen.getByText('Standard · 长上下文')).toBeInTheDocument();expect(screen.getByText('Batch · 短上下文')).toBeInTheDocument();await user.click(screen.getByRole('button',{name:'购买 Credits 参考'}));expect(screen.getByText('Standard · Codex Credits')).toBeInTheDocument();
 await user.click(screen.getByRole('tab',{name:'订阅与额度'}));await user.click(screen.getByRole('tab',{name:'模型价格'}));await user.click(screen.getByText('近30天已使用'));await waitFor(()=>expect(screen.getAllByRole('link',{name:'查看用量'})).toHaveLength(1));expect(screen.getByRole('link',{name:'查看用量'})).toHaveAttribute('href','/usage/models?provider=cursor&model=Composer%202.5%20(Fast)');
});

it('preserves historical version deep links and reads old prices independently from the current reference',async()=>{
 const base={provider:'codex',model:'gpt-4.1',mode:'Standard · 本机历史基础文本',currency:'USD',unit:'1M tokens',input_price:'2',cached_price:'0.5',cache_write_price:null,output_price:'8',source_url:'https://developers.openai.com/api/docs/pricing',verified_at_ms:Date.UTC(2026,9,2),effective_from_ms:Date.UTC(2026,9,2),notes:''};
 const models=[{...base,key:'current',version:'reference',evidence:'current',input_price:'9'},{...base,key:'old',version:'old-version',evidence:'historical'},{...base,key:'new',version:'new-version',evidence:'historical',input_price:'3'}];
 vi.stubGlobal('fetch',async()=>new Response(JSON.stringify({code:200,data:{version:'test',models,plans:[]}})));
 render(<QueryClientProvider client={createQueryClient()}><MemoryRouter initialEntries={['/pricing?provider=codex&model=gpt-4.1&version=old-version']}><Pricing /></MemoryRouter></QueryClientProvider>);
 await screen.findByText('gpt-4.1');expect(screen.getByRole('radio',{name:'历史计价'})).toBeChecked();expect(screen.getByText('$2.00')).toBeInTheDocument();expect(screen.queryByText('$9.00')).not.toBeInTheDocument();await userEvent.setup().click(screen.getByText('相关模型'));expect(await screen.findByText('$9.00')).toBeInTheDocument();await userEvent.setup().click(screen.getByText('历史计价'));expect(await screen.findByText('$2.00')).toBeInTheDocument();
});

it('keeps an actually used non-text model with its own pricing unit',async()=>{
 const models=[{key:'image',provider:'grok',model:'grok-imagine-image',mode:'1K',currency:'USD',unit:'1 image',input_price:null,cached_price:null,cache_write_price:null,output_price:'0.02',version:'reference',source_url:'https://docs.x.ai',verified_at_ms:Date.UTC(2026,9,2),effective_from_ms:null,evidence:'current',notes:''}];
 const summary=summaryFixture(),usage={range:summary.range,scope:summary.scope,totals:summary.totals,coverage:summary.coverage,models:[{provider:'grok',model:'grok-imagine-image',totals:summary.totals}],model_days:[],trend:[],providers:[],cursor_pools:[],model_cost_rounding_delta_micro_usd:'0',trend_cost_rounding_delta_micro_usd:'0'};
 vi.stubGlobal('fetch',async(path:RequestInfo|URL)=>new Response(JSON.stringify({code:200,data:String(path).includes('/statistics/usage')?usage:{version:'test',models,plans:[]}})));
 render(<QueryClientProvider client={createQueryClient()}><MemoryRouter><Pricing /></MemoryRouter></QueryClientProvider>);
 await screen.findByText('grok-imagine-image');expect(screen.getByText('USD / 1 image')).toBeInTheDocument();expect(screen.getByText('$0.02')).toBeInTheDocument();expect(screen.queryByText(/USD \/ 百万 Token/)).not.toBeInTheDocument();
});

it('groups real subscription tiers and keeps annual, regional and unknown price evidence',async()=>{
 vi.stubGlobal('fetch',async()=>new Response(JSON.stringify({code:200,data:{version:'test',models:[],plans:publicPlans}})));
 render(<QueryClientProvider client={createQueryClient()}><MemoryRouter><Pricing initialTab="plans"/></MemoryRouter></QueryClientProvider>);
 await screen.findByRole('heading',{name:/^Pro$/});expect(screen.getAllByRole('heading',{level:3})).toHaveLength(4);expect(screen.queryByText('示例账号在用')).not.toBeInTheDocument();
 const user=userEvent.setup();await user.click(screen.getByText('团队与企业'));expect(await screen.findByRole('heading',{name:'Business'})).toBeInTheDocument();expect(screen.getByText('$25.00')).toBeInTheDocument();
 await user.click(screen.getByRole('combobox',{name:'Business套餐档位'}));await user.click(screen.getByText('Business · $20.00 · 每席位/月（年付）',{exact:true}));expect(await screen.findByText('$20.00')).toBeInTheDocument();expect(screen.getAllByText(/年付/).length).toBeGreaterThan(0);
 await user.click(screen.getByRole('tab',{name:/^Cursor$/}));await user.click(screen.getByText('地区与其他渠道'));expect(await screen.findByText('₹649.00')).toBeInTheDocument();expect(screen.getAllByText('仅印度，官网含税价').length).toBeGreaterThan(0);
 await user.click(screen.getByRole('tab',{name:/^Grok$/}));expect(await screen.findByRole('heading',{name:'SuperGrok Plus'})).toBeInTheDocument();await user.click(screen.getByText('个人'));expect(await screen.findByRole('heading',{name:'SuperGrok Lite'})).toBeInTheDocument();expect(screen.getAllByText('未公开')).toHaveLength(2);expect(screen.queryByRole('heading',{name:'SuperGrok Plus'})).not.toBeInTheDocument();
 await user.click(screen.getByRole('tab',{name:'模型价格'}));expect(screen.getByRole('radio',{name:'相关模型'})).toBeChecked();
});

it('shows DSH OpenAI reference and historical prices with DSH usage links',async()=>{
 const base={provider:'dsh',model:'gpt-6.1-sol',mode:'OpenAI Standard · API 公价估算',currency:'USD',unit:'1M tokens',input_price:'2',cached_price:'0.1',cache_write_price:null,output_price:'10',version:'openai-api-2026-09-29',source_url:'https://developers.openai.com/api/docs/pricing',verified_at_ms:Date.UTC(2026,8,30),effective_from_ms:Date.UTC(2026,8,29),notes:'不是 Codex 订阅实际扣费或额度'};
 vi.stubGlobal('fetch',async()=>new Response(JSON.stringify({code:200,data:{version:'test',models:[{...base,key:'reference',evidence:'current'},{...base,key:'history',evidence:'historical'}],plans:[]}})));
 render(<QueryClientProvider client={createQueryClient()}><MemoryRouter initialEntries={['/pricing?provider=dsh']}><Pricing /></MemoryRouter></QueryClientProvider>);
 await screen.findByText('GPT-6.1 Sol');expect(screen.getByText('$2.00')).toBeInTheDocument();expect(screen.getByRole('link',{name:'查看用量'})).toHaveAttribute('href','/usage/models?provider=dsh&model=gpt-6.1-sol');
 await userEvent.setup().click(screen.getByText('历史计价'));expect(await screen.findByText('GPT-6.1 Sol')).toBeInTheDocument();expect(screen.getByText('$0.10')).toBeInTheDocument();
});

it('shows unused Terra and its retention, Batch and Flex conditions from the new public catalog',async()=>{
 const models=(await import('../../../internal/service/catalog_srv/models-20261027.json')).default;
 vi.stubGlobal('fetch',async()=>new Response(JSON.stringify({code:200,data:{version:'reference-2026-10-27',models,plans:[]}})));
 render(<QueryClientProvider client={createQueryClient()}><MemoryRouter initialEntries={['/pricing?provider=codex']}><Pricing /></MemoryRouter></QueryClientProvider>);
 const row=await screen.findByRole('row',{name:/GPT-6\.1 Terra Standard · 短上下文/});
 expect(within(row).getByText('$1.00')).toBeInTheDocument();
 expect(within(row).getByText('$0.05')).toBeInTheDocument();
 expect(within(row).getByText('$5.00')).toBeInTheDocument();
 expect(within(row).getByRole('link',{name:'查看用量'})).toHaveAttribute('href','/usage/models?provider=codex&model=gpt-6.1-terra');
 const user=userEvent.setup();await user.click(within(row).getByRole('button',{name:/展开行|Expand row/}));
 await user.click(screen.getByRole('button',{name:'其他计费条件（15）'}));
 expect(screen.getByText('Standard · 短上下文 · 缓存12小时')).toBeInTheDocument();
 expect(screen.getByText('Batch · 短上下文')).toBeInTheDocument();
 expect(screen.getByText('Flex · 长上下文')).toBeInTheDocument();
 expect(screen.getByText('Fast · 长上下文 · 缓存12小时')).toBeInTheDocument();
});

it('shows both GPT-6.2 models before use and distinguishes the Ultrafast rate periods',async()=>{
 const models=(await import('../../../internal/service/catalog_srv/models-20261118.json')).default;
 const summary=summaryFixture();
 vi.stubGlobal('fetch',async(path:RequestInfo|URL)=>new Response(JSON.stringify({code:200,data:String(path).includes('/statistics/usage')?{...summary,models:[]}:{version:'reference-2026-11-18',models,plans:[]}})));
 render(<QueryClientProvider client={createQueryClient()}><MemoryRouter initialEntries={['/pricing?provider=codex']}><Pricing /></MemoryRouter></QueryClientProvider>);
 const astra=await screen.findByRole('row',{name:/GPT-6\.2 Astra Standard · 短上下文/});
 const sol=screen.getByRole('row',{name:/GPT-6\.2 Sol Standard · 短上下文/});
 expect(within(astra).getByText('$8.00')).toBeInTheDocument();
 expect(within(sol).getByText('$2.00')).toBeInTheDocument();
 const user=userEvent.setup();
 await user.click(within(astra).getByRole('button',{name:/展开行|Expand row/}));
 await user.click(screen.getByRole('button',{name:/^其他计费条件/}));
 expect(within(screen.getByText('Ultrafast · 短上下文 · 促销期').closest('tr')!).getByText('$24.00')).toBeInTheDocument();
 expect(within(screen.getByText('Ultrafast · 短上下文 · 促销结束后').closest('tr')!).getByText('$48.00')).toBeInTheDocument();
 await user.click(screen.getByRole('button',{name:'购买 Credits 参考'}));
 expect(screen.getByText(/购买 Credits 和符合条件的企业 PAYG 促销适用至 2027-02-28/)).toBeInTheDocument();
 expect(within(screen.getByText('Ultrafast · 促销期 · Codex Credits').closest('tr')!).getByText('无单独收费')).toBeInTheDocument();
});

it('finds unused 6.3 Astra by name and ID and separates its API rates from purchased Credits',async()=>{
 const astra=(await import('../../../internal/service/catalog_srv/models-20261212.json')).default;
 const previous=(await import('../../../internal/service/catalog_srv/models-20261118.json')).default;
 const catalog={version:'reference-2026-12-12',models:[...astra,...previous],plans:[]};
 vi.stubGlobal('fetch',async(path:RequestInfo|URL)=>new Response(JSON.stringify({code:200,data:String(path).includes('/statistics/usage')?{...summaryFixture(),models:[]}:catalog})));
 render(<QueryClientProvider client={createQueryClient()}><MemoryRouter initialEntries={['/pricing?provider=codex']}><Pricing /></MemoryRouter></QueryClientProvider>);
 const row=await screen.findByRole('row',{name:/GPT-6\.3 Astra Standard · 短上下文/});
 expect(within(row).getByText('$8.00')).toBeInTheDocument();
 expect(within(row).getByRole('link',{name:'查看用量'})).toHaveAttribute('href','/usage/models?provider=codex&model=gpt-6.3-astra');
 const search=screen.getByLabelText('搜索模型价格');
 for(const value of ['6.3','6.3 Astra','GPT-6.3 Astra','gpt-6.3-astra']){
  fireEvent.change(search,{target:{value}});
  expect(screen.getByText('GPT-6.3 Astra')).toBeInTheDocument();
  expect(screen.queryByText('GPT-6.2 Astra')).not.toBeInTheDocument();
 }
 fireEvent.change(search,{target:{value:'astra'}});
 expect(screen.getByText('GPT-6.2 Astra')).toBeInTheDocument();
 expect(screen.queryByText('GPT-6.2 Sol')).not.toBeInTheDocument();
 const user=userEvent.setup();
 await user.click(within(row).getByRole('button',{name:/展开行|Expand row/}));
 expect(screen.getByText('gpt-6.3-astra')).toBeInTheDocument();
 expect(screen.getByText(/后台请求.*30%.*40%/)).toBeInTheDocument();
 await user.click(screen.getByRole('button',{name:'其他计费条件（11）'}));
 expect(screen.getByText('Batch · 长上下文 · 缓存12小时')).toBeInTheDocument();
 expect(screen.queryByText(/^(Ultrafast|Flex) ·/)).not.toBeInTheDocument();
 await user.click(screen.getByRole('button',{name:'购买 Credits 参考'}));
 expect(screen.getByText(/Business.*2026-12-31/)).toBeInTheDocument();
 expect(screen.getByText(/音频按每秒 20 个输入 Token/)).toBeInTheDocument();
});

it('shows Antigravity versioned phased API reference catalog and estimate disclosure',async()=>{
 const base={provider:'agy',model:'gemini-4-carbon',currency:'USD',unit:'1M tokens',cache_write_price:null,source_url:'agy_provider_api_pricing',verified_at_ms:Date.UTC(2026,10,25),notes:'Antigravity 公开 API 参考价格目录，按请求时间适用生效阶段单价；不是实际订阅账单，未收录模型保持未定价。'};
 const models=[
  {...base,key:'agy:gemini-4-carbon:agy-api-2026-11-25:phase1:reference',mode:'Antigravity · API 参考目录 (phase1)',input_price:'2',cached_price:'0.1',output_price:'10',version:'agy-api-2026-11-25:phase1',effective_from_ms:Date.UTC(2026,10,25),evidence:'current'},
  {...base,key:'agy:gemini-4-carbon:agy-api-2026-11-25:phase1',mode:'Antigravity · API 公价估算 (phase1)',input_price:'2',cached_price:'0.1',output_price:'10',version:'agy-api-2026-11-25:phase1',effective_from_ms:Date.UTC(2026,10,25),evidence:'historical'},
  {...base,key:'agy:gemini-4-carbon:agy-api-2026-11-25:phase2',mode:'Antigravity · API 公价估算 (phase2)',input_price:'4',cached_price:'0.2',output_price:'20',version:'agy-api-2026-11-25:phase2',effective_from_ms:Date.UTC(2026,11,1),evidence:'historical'},
 ];
 vi.stubGlobal('fetch',async(path:RequestInfo|URL)=>new Response(JSON.stringify({code:200,data:String(path).includes('/statistics/usage')?{...summaryFixture(),models:[],model_days:[],cursor_pools:[],model_cost_rounding_delta_micro_usd:'0'}:{version:'reference-2026-11-18',models,plans:[]}})));
 render(<QueryClientProvider client={createQueryClient()}><MemoryRouter initialEntries={['/pricing?provider=agy']}><Pricing /></MemoryRouter></QueryClientProvider>);
 const row=await screen.findByRole('row',{name:/gemini-4-carbon/});
 expect(within(row).getByText('Antigravity')).toBeInTheDocument();
 expect(within(row).getByText('$2.00')).toBeInTheDocument();
 expect(within(row).getByRole('link',{name:'查看用量'})).toHaveAttribute('href','/usage/models?provider=agy&model=gemini-4-carbon');
 expect(screen.getByText(/agy-api-2026-11-25/)).toBeInTheDocument();
 expect(screen.getByText(/模型 API 公价估算，非实际账单/)).toBeInTheDocument();
 const user=userEvent.setup();
 await user.click(within(row).getByRole('button',{name:/展开行|Expand row/}));
 expect(await screen.findByText('Antigravity 版本化 API 参考目录')).toBeInTheDocument();
 await user.click(screen.getByRole('button',{name:'历史计价证据（2）'}));
 expect(screen.getByText('agy-api-2026-11-25:phase2')).toBeInTheDocument();
 expect(screen.getByText('$4.00')).toBeInTheDocument();
});

it('shows Antigravity subscription tiers with Google AI Ultra switcher and Enterprise contract',async()=>{
 expect(sourceLink('https://one.google.com/about/google-ai-plans/')).toBeTruthy();
 expect(sourceLink('https://antigravity.google/')).toBeTruthy();
 vi.stubGlobal('fetch',async()=>new Response(JSON.stringify({code:200,data:{version:'test',models:[],plans:[...publicPlans,...agyPlans]}})));
 render(<QueryClientProvider client={createQueryClient()}><MemoryRouter initialEntries={['/pricing?provider=agy&tab=plans']}><Pricing /></MemoryRouter></QueryClientProvider>);
 await screen.findByRole('heading',{name:'Google AI Ultra'});
 expect(screen.getByRole('heading',{name:'Free'})).toBeInTheDocument();
 expect(screen.getByRole('heading',{name:'Google AI Pro'})).toBeInTheDocument();
 expect(screen.getByText('$99.99')).toBeInTheDocument();
 const user=userEvent.setup();
 await user.click(screen.getByRole('combobox',{name:'Google AI Ultra套餐档位'}));
 await user.click(screen.getByText('Google AI Ultra 20x · $199.99 · 月付',{exact:true}));
 expect(await screen.findByText('$199.99')).toBeInTheDocument();
 await user.click(screen.getByText('团队与企业'));
 expect(await screen.findByRole('heading',{name:'Gemini Enterprise'})).toBeInTheDocument();
 expect(screen.getByText('联系销售')).toBeInTheDocument();
});

it('links a used Helium tier to the family and preserves the exact cached rate',async()=>{
 const models=[{key:'helium',provider:'agy',model:'gemini-helium',currency:'USD',unit:'1M tokens',evidence:'current',mode:'API 公价',input_price:'1.5',cached_price:'0.075',output_price:'7.5',source_url:'agy_provider_api_pricing',verified_at_ms:Date.UTC(2026,11,20)}];
 const usage={...summaryFixture(),models:[{provider:'agy',model:'gemini-helium-high'}],model_days:[],cursor_pools:[],model_cost_rounding_delta_micro_usd:'0'};
 vi.stubGlobal('fetch',async(path:RequestInfo|URL)=>new Response(JSON.stringify({code:200,data:String(path).includes('/statistics/usage')?usage:{version:'reference-2026-12-20',models,plans:[]}})));
 render(<QueryClientProvider client={createQueryClient()}><MemoryRouter initialEntries={['/pricing?provider=agy']}><Pricing /></MemoryRouter></QueryClientProvider>);
 const row=await screen.findByRole('row',{name:/Gemini Helium/});
 expect(await within(row).findByText('已使用')).toBeInTheDocument();
 expect(within(row).getByText('$0.075')).toBeInTheDocument();
 expect(within(row).getByRole('link',{name:'查看用量'})).toHaveAttribute('href','/usage/models?provider=agy&model=gemini-helium');
});

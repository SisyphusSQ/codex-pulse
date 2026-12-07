import type {StatsFilter} from '../api/statistics';
import type {SubscriptionUpdate} from '../api/subscriptions';
import type {AccountModelUsageResponse,QuotaWindow} from '../api/quotas';
import {initialFilter} from '../components/StatsFilters';
import {reviewCapacity} from './reviewCapacity';
import {isActiveModelUsageWindow,reviewCatalog,reviewClients,reviewDevices,reviewModelUsage,reviewNow,reviewPace,reviewProjects,reviewQuota,reviewSessions,reviewSubscription,reviewSummary,reviewSourceUsage,reviewUsage,type ReviewScenario} from './reviewFixtures';

export type ReviewModelUsage=Pick<AccountModelUsageResponse,'recorded_tokens'|'models'>;
export type ReviewModelUsageInput=ReviewModelUsage|Record<string,ReviewModelUsage>;

function isDirectModelUsage(value:ReviewModelUsageInput):value is ReviewModelUsage {
 return 'recorded_tokens' in value&&'models' in value;
}

function resolveReviewModelUsage(scenario:ReviewScenario,window:QuotaWindow,override?:ReviewModelUsageInput):ReviewModelUsage {
 if(!isActiveModelUsageWindow(window))return {recorded_tokens:null,models:[]};
 if(override){
  if(isDirectModelUsage(override))return override;
  const matched=override[window.key];
  if(matched)return matched;
 }
 return reviewModelUsage(scenario,window);
}

// 仅由 Storybook 加载。所有 /api 请求拦在当前 iframe；未配置路由返回 501，不透传中心。
export function installReviewApi(scenario:ReviewScenario,modelUsage?:ReviewModelUsageInput) {
 const previous=window.fetch;
 const clients=structuredClone(reviewClients);
 let signedIn=scenario!=='anonymous';
 const session=()=>({client_id:'story-browser',name:'Storybook · 合成管理浏览器',purpose:'admin',csrf:'synthetic-story-only',expires_at_ms:null});
 const subscriptions=new Map<string,ReturnType<typeof reviewSubscription>>();
 function response(data:unknown,status=200) {return new Response(JSON.stringify({code:status,data}),{status,headers:{'Content-Type':'application/json'}});}
 const mock:typeof fetch=async(input,init)=>{
  const raw=typeof input==='string'?input:input instanceof URL?input.href:input.url;
  const url=new URL(raw,location.href);
  if(!url.pathname.startsWith('/api/'))return previous(input,init);
  const signal=init?.signal??(input instanceof Request?input.signal:null);
  if(signal?.aborted)throw new DOMException('Aborted','AbortError');
  const path=url.pathname,method=init?.method??(input instanceof Request?input.method:'GET');
  const filter={...initialFilter(),...Object.fromEntries(url.searchParams)} as StatsFilter;
  const summary=()=>{
   const v=reviewSummary(filter);
   if(scenario==='empty'){
    const unknown={...v.totals,input_tokens:null,cached_tokens:null,cache_write_tokens:null,output_tokens:null,reasoning_tokens:null,total_tokens:null,cost_micro_usd:null,reported_charge_micro_usd:null,cost_status:'unknown',sessions:0,invocations:0};
    v.totals=unknown;v.heatmap_totals=unknown;
    v.providers=[];v.models=[];v.devices=[];v.trend=[];v.tools=[];v.skills=[];v.top_sessions=[];
    v.activity_timeline=v.activity_timeline.map(r=>({...r,tokens:null,sessions:null}));
    v.weekday_hours=v.weekday_hours.map(r=>({...r,tokens:null,sessions:0,session_count:null}));
    v.heatmap=v.heatmap.map(r=>({...r,totals:unknown}));
    v.heatmap_activity={total_tokens:null,peak_daily_tokens:null,active_days:null,current_streak_days:null,longest_streak_days:null,observed_days:0,unknown_days:v.heatmap.length};
   }
   return v;
  },usage=()=>reviewUsage(filter);
  const recordPage=<T,>(items:T[])=>({range:summary().range,scope:'synthetic-design-fixture',page:{page:1,limit:50,total:items.length},items,totals:summary().totals,coverage:summary().coverage});
  if(path==='/api/v1/session')return signedIn?response(session()):response(null,401);
  if(method==='POST'&&path==='/api/v1/pair'){signedIn=true;return response(session());}
  if(method==='POST'&&path==='/api/v1/logout'){signedIn=false;return response({applied:true});}
  if(method==='GET'){
   if(scenario==='error'&&path!=='/api/v1/version')return response(null,503);
   if(path==='/api/v1/version')return response({version:'设计预览',commit:'合成样本',built_at:'',reporting_protocol:1,throughput_capsule:1,schema:11});
   if(path==='/api/v1/catalog')return response(reviewCatalog);
   if(['/api/v1/statistics/summary','/api/v1/statistics/annual','/api/v1/statistics/totals','/api/v1/statistics/activity','/api/v1/statistics/top-sessions','/api/v1/statistics/providers','/api/v1/statistics/models'].includes(path))return response(summary());
   if(path==='/api/v1/statistics/source-usage')return response(scenario==='empty'?{...reviewSourceUsage(filter),items:[]}:reviewSourceUsage(filter));
   if(path==='/api/v1/statistics/usage'){const v=usage();if(scenario==='empty'){v.models=[];v.model_days=[];v.trend=[];v.providers=[];v.totals={...v.totals,total_tokens:null,cost_micro_usd:null,cost_status:'unknown'};}return response(v);}
   if(path==='/api/v1/devices/status')return response(scenario==='empty'?[]:reviewDevices);
   if(path==='/api/v1/clients')return response({clients:scenario==='empty'?[]:clients});
   if(path==='/api/v1/quotas/capacity')return response(scenario==='empty'?{version:'quota-capacity-v1',scope:'center_observed_only',evaluated_at_ms:reviewNow,windows:[],constraints:[]}:reviewCapacity(scenario,url.searchParams));
   if(path==='/api/v1/quotas/model-usage'){
    const q=reviewQuota(scenario);
    const provider=url.searchParams.get('provider');
    const window=q.windows.find(w=>w.key===url.searchParams.get('window_key')&&w.account_key===url.searchParams.get('account_key')&&(!provider||w.provider===provider));
    if(!window)return response(null,404);
    const usage=resolveReviewModelUsage(scenario,window,modelUsage);
    return response({
     evaluated_at_ms:q.evaluated_at_ms,
     window_start_at_ms:window.current.window_start_at_ms,
     resets_at_ms:window.current.resets_at_ms,
     ...usage,
    });
   }
   if(path==='/api/v1/quotas'||path==='/api/v1/quotas/pace'||path==='/api/v1/quotas/accounts'){
    const data=path.endsWith('/pace')?reviewPace(scenario):reviewQuota(scenario);
    if('credits' in data&&modelUsage){
     for(const w of data.windows){
      if(isActiveModelUsageWindow(w,data.evaluated_at_ms)){
       w.recorded_tokens=resolveReviewModelUsage(scenario,w,modelUsage).recorded_tokens;
      }
     }
    }
    const match=(a:{provider:string;account_key:string|null})=>(!filter.provider||a.provider===filter.provider)&&(!url.searchParams.get('account_key')||a.account_key===url.searchParams.get('account_key'));
    const matchWindow=(w:{provider:string;account_key:string|null;key:string})=>match(w)&&(!url.searchParams.get('window_key')||w.key===url.searchParams.get('window_key'));
    if('credits' in data){data.windows=data.windows.filter(matchWindow);data.credits=data.credits.filter(match);data.paid_credits=data.paid_credits?.filter(c=>match({provider:'codex',account_key:c.account_key}));}
    else data.windows=data.windows.filter(matchWindow);
    data.accounts=data.accounts.filter(a=>(!filter.provider||a.provider===filter.provider)&&(!url.searchParams.get('account_key')||a.key===url.searchParams.get('account_key')));
    if('credits' in data){
     if(path.endsWith('/accounts')){data.windows=[];data.credits=[];}
     for(const w of data.windows){w.observation_count=w.observations.length;w.distinct_clients=new Set(w.observations.map(o=>o.client_id)).size;if(url.searchParams.get('view')==='summary'){delete w.observation_count;w.observations=[];w.cycles=[];}else if(url.searchParams.get('view')==='evidence'){const page=Number(url.searchParams.get('page')??1),limit=Number(url.searchParams.get('limit')??20);w.observations=w.observations.slice((page-1)*limit,page*limit);}}
    }
    if(scenario==='empty'){data.accounts=[];data.windows=[];if('credits' in data){data.credits=[];data.paid_credits=[];}}
    return response(data);
   }
   if(path==='/api/v1/sessions'){
    const search=(url.searchParams.get('search')??'').trim().toLowerCase();
    const items=scenario==='empty'?[]:reviewSessions.filter(s=>(!filter.provider||s.provider===filter.provider)&&(!filter.client_id||s.sources.some(src=>src.client_id===filter.client_id))&&(!search||s.title.toLowerCase().includes(search)||(s.session_id??'').toLowerCase().includes(search)));
    return response(recordPage(items));
   }
   if(path==='/api/v1/projects')return response(recordPage(scenario==='empty'?[]:reviewProjects));
   if(path.startsWith('/api/v1/sessions/')){const session=reviewSessions.find(s=>s.id===decodeURIComponent(path.split('/').pop()??''));return session?response({session,range:summary().range,trend:summary().trend,tools:summary().tools,skills:summary().skills,coverage:summary().coverage}):response(null,404);}
   if(path.startsWith('/api/v1/projects/')){const project=reviewProjects.find(p=>p.id===decodeURIComponent(path.split('/').pop()??''));return project?response({project,sessions:recordPage(reviewSessions.filter(s=>s.project_id===project.id)),trend:summary().trend,models:summary().models}):response(null,404);}
  }
  const account=path.match(/^\/api\/v1\/accounts\/([^/]+)\/subscription$/)?.[1];
  if(account){
   const id=decodeURIComponent(account),current=subscriptions.get(id)??reviewSubscription(id);
   if(method==='GET')return response(current);
   if(method==='POST'){
    const update=JSON.parse(String(init?.body??'{}')) as SubscriptionUpdate;
    if(update.expected_revision!==current.revision)return response(null,409);
    const next={...current,...update,revision:String(BigInt(current.revision)+1n),resolved_plan:update.manual_plan??current.automatic_plan,updated_at_ms:reviewNow};
    subscriptions.set(id,next);return response(next);
   }
  }
  if(method==='POST'&&path.endsWith('/rename')){const id=decodeURIComponent(path.split('/').at(-2)??''),client=clients.find(c=>c.id===id);if(!client)return response(null,404);client.name=(JSON.parse(String(init?.body)) as {name:string}).name;return response({applied:true});}
  return response(null,501);
 };
 window.fetch=mock;
 return ()=>{if(window.fetch===mock)window.fetch=previous;};
}

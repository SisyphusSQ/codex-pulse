import type { CapacityEstimate, CapacityResponse } from '../api/quotas';
import { astraScenarios, capacityFixture } from '../test/capacityFixture';
import { reviewQuota, type ReviewScenario } from './reviewFixtures';

const known = (value:string) => ({value,reason:''});
const missing = (reason:string) => ({value:null,reason});
const unavailable = (reason:string):CapacityEstimate => ({tokens:missing(reason),api_micros:missing(reason),full_tokens:missing(reason),full_api_micros:missing(reason),method:'none'});

// 只给完整 Storybook 页面提供合成响应，不计算业务预测、不请求真实中心。
export function reviewCapacity(scenario:ReviewScenario, params:URLSearchParams):CapacityResponse {
 const quota=reviewQuota(scenario),base=capacityFixture().windows[0];
 const provider=params.get('provider'),account=params.get('account_key'),client=params.get('client_id');
 const windows:CapacityResponse['windows']=quota.windows.filter(w=>w.account_key===account&&(!provider||w.provider===provider)&&(!client||w.current.selected_client_id===client)).map(w=>{
  const reason=scenario==='unknown'?'identity_unknown':w.current.conflict?'source_conflict':w.current.freshness!=='fresh'?'evidence_stale':w.provider!=='codex'&&w.provider!=='agy'?'identity_unknown':'';
  const recent:CapacityEstimate=reason?unavailable(reason):{...base.recent,tokens:known('15000000'),api_micros:known('12000000')};
  return {...base,provider:w.provider,account:account!,pool:w.limit_id,window:w.key,rule:quota.accounts.find(a=>a.key===account)?.plan??'synthetic-plan',evaluated_at_ms:quota.evaluated_at_ms,snapshot_at_ms:w.current.observed_at_ms??0,start_ms:w.current.window_start_at_ms??0,reset_ms:w.current.resets_at_ms??0,state:reason?'unavailable':'available',reason,recent,
   baseline_model:w.provider==='agy'?'gemini-4-neon':base.baseline_model,evidence:reason?{intervals:0,span_ms:0,consumed_pp:0,from_ms:0,through_ms:0,components:[],models:[]}:{...base.evidence,from_ms:quota.evaluated_at_ms-2_400_000,through_ms:quota.evaluated_at_ms},
   models:(w.provider==='codex'?['gpt-6-astra','gpt-6-sol','gpt-6-luna','gpt-6.1-sol','gpt-6.1-terra','gpt-6.2-astra','gpt-6.2-sol'].map((id,i)=>({...base.models[i===0?0:1],id,name:`GPT-${id.slice(4).replace(/-([a-z])/,(_,letter:string)=>` ${letter.toUpperCase()}`)}`})):base.models.slice(0,2)).map((m,i)=>({...m,...(w.provider==='agy'?{id:i===0?'gemini-4-neon':'gemini-4-hydrogen',name:i===0?'Gemini 4 Neon':'Gemini 4 Hydrogen'}:{}),pool:reason?'':w.limit_id,support:reason?'unknown':'confirmed',access:reason?'unknown':'confirmed',estimate:reason?unavailable(reason):i===0?{...m.estimate,tokens:known('12000000'),api_micros:known('12000000'),full_tokens:known('40000000')}:i===1?{...m.estimate,tokens:known('3000000'),api_micros:known('12000000'),full_tokens:known('10000000')}:{...m.estimate,tokens:known('3000000'),api_micros:known('12000000'),full_tokens:known('10000000'),full_api_micros:known('40000000'),method:'api_reference'}})),
  };
 });
 for(const w of windows){
  if(w.provider!=='codex'||w.pool!=='codex')continue;
  const [baseline,astra]=astraScenarios();
  if(!w.reason){
   w.models=w.models.map(m=>m.id===baseline.id?baseline:m);
   w.price_version='openai-api-2026-12-11';
   w.evidence={...w.evidence,intervals:11,models:['gpt-6-astra',baseline.id,astra.id]};
  }
  // 未确认场景也保留目标行，不能把其他窗口的政策依据带过来。
  w.models.push(w.reason?{...astra,pool:'',support:'unknown',access:'unknown',samples:0,estimate:unavailable(w.reason)}:astra);
 }
 // 合成的官方共享池与窗口，复用完整账号页面展示参考依据。
 const agyWindows=windows.filter(w=>w.provider==='agy'&&w.pool==='agy.gemini');
 if(agyWindows.length){
  const grouped=agyWindows.map(w=>{
   const minutes=(w.reset_ms-w.start_ms)/60000,weekly=minutes===10080,pool='agy.group:storybook-gemini';
   return {...w,pool,pool_name:'Gemini Models',window:`${pool}:${weekly?'week':'5h'}`,window_minutes:weekly?10080:300,baseline_model:'',models:w.models.map((m,i)=>({...m,pool,samples:0,rate_pp_per_usd:null,multiplier:null,estimate:w.reason?unavailable(w.reason):{...m.estimate,full_api_micros:known(weekly?'600000000':'150000000'),full_tokens:known(weekly?(i?'800000000':'200000000'):(i?'200000000':'50000000')),method:'reference_budget',basis:{source:'example_budget',version:'agy-example-budget-v1',token_basis:'uncached_input',full_api_micros:weekly?'600000000':'150000000',input_micros_per_million:i?'750000':'3000000'}}}))};
  });
  windows.splice(0,windows.length,...windows.filter(w=>w.provider!=='agy'),...grouped);
 }
 if((!provider||provider==='codex')&&(!client||windows.length)){
  for(const {credit} of quota.paid_credits?.filter(c=>c.account_key===account)??[]){
   const reason=credit.freshness==='conflict'?'source_conflict':credit.freshness!=='fresh'?'evidence_stale':credit.balance===undefined?'budget_unknown':'';
   const recent:CapacityEstimate=reason?unavailable(reason):{tokens:known('1250000000'),api_micros:known('2500000000'),full_tokens:missing('official_balance'),full_api_micros:missing('official_balance'),method:'official_rate'};
   windows.push({...base,account:account!,pool:`credits:${credit.limitId}`,window:`credits:${credit.limitId}`,rule:'codex-credits-standard-2026-12-11',evaluated_at_ms:quota.evaluated_at_ms,snapshot_at_ms:credit.observedAtMs,start_ms:0,reset_ms:0,state:reason?'unavailable':'available',reason,budget_unit:'microcredits',recent,evidence:{intervals:0,span_ms:0,consumed_pp:0,from_ms:0,through_ms:0,components:reason?[]:['10000000','0','0','0'],models:reason?[]:['gpt-6.2-sol']},models:[{id:'gpt-6.2-sol',name:'GPT-6.2 Sol',pool:`credits:${credit.limitId}`,variant:'Standard',support:'confirmed',access:'confirmed',estimate:recent},
    {id:'gpt-6.3-astra',name:'GPT-6.3 Astra',pool:`credits:${credit.limitId}`,variant:'Standard',support:'reference',access:'unknown',estimate:reason?unavailable(reason):{...recent,tokens:known('312500000')}}]});
  }
 }
 return {version:'quota-capacity-v4',scope:'center_observed_only',evaluated_at_ms:quota.evaluated_at_ms,windows,constraints:[]};
}

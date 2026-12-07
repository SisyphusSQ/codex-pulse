import type { CapacityEstimate, CapacityMetric, CapacityResponse } from '../api/quotas';
const known=(value:string):CapacityMetric=>({value,reason:''});
const missing=(reason:string):CapacityMetric=>({value:null,reason});
export function capacityFixture():CapacityResponse{
 const estimate:CapacityEstimate={tokens:known('30000000'),api_micros:known('24000000'),full_tokens:known('50000000'),full_api_micros:known('40000000'),method:'model_calibration'};
 return {version:'quota-capacity-v3',evaluated_at_ms:1796558400000,scope:'center_observed_only',windows:[{
  provider:'codex',account:'synthetic-account',pool:'codex',window:'synthetic-week',scope:'center_observed_only',rule:'synthetic-plan',price_version:'synthetic-price',evaluated_at_ms:1796558400000,snapshot_at_ms:1796558300000,start_ms:1796558400000-86400000,reset_ms:1796558400000-86400000+10080*60000,state:'available',reason:'',budget_unit:'subscription_percent',recent:estimate,baseline_model:'gpt-6-astra',
  evidence:{intervals:4,span_ms:2400000,consumed_pp:20,from_ms:1796556000000,through_ms:1796558400000,components:['8000000','1500000','0','500000'],models:['gpt-6-astra']},
  models:[
   {id:'gpt-6-astra',name:'GPT-6 Astra',pool:'codex',variant:'',support:'confirmed',access:'confirmed',samples:4,rate_pp_per_usd:'2.5000',multiplier:'1.00',estimate},
   {id:'gpt-6.2-sol',name:'GPT-6.2 Sol',pool:'codex',variant:'',support:'reference',access:'unknown',samples:0,rate_pp_per_usd:'2.5000',multiplier:'1.00',estimate:{...estimate,tokens:known('24000000'),full_tokens:known('40000000'),method:'api_reference'}},
   {id:'gpt-6.2-astra',name:'GPT-6.2 Astra',pool:'codex',variant:'',support:'confirmed',access:'confirmed',samples:0,estimate:{tokens:known('0'),api_micros:missing('price_unknown'),full_tokens:missing('evidence_sparse'),full_api_micros:missing('price_unknown'),method:'confirmed_zero'}},
  ],
 }],constraints:[]};
}

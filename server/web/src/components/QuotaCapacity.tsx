import { useState } from 'react';
import { Collapse, Tag, Typography } from 'antd';
import { getCapacity, type CapacityMetric, type CapacityResponse, type CapacityScenario, type CapacityWindow, type QuotaFilter } from '../api/quotas';
import { sourceLink } from '../api/catalog';
import { dollars, tokens, quotaLimitLabel, dateTime } from '../format';
import { useFeedbackQuery } from './QueryNotifications';
import { ErrorState, LoadingState } from './QueryState';
import './quotaCapacity.css';

export const capacityReasons:Record<string,string>={
 identity_unknown:'账号身份尚未确认',pool_unknown:'模型与额度池对应关系待确认',model_support_unknown:'平台支持状态待确认',permission_unknown:'账号模型权限待确认',
 evidence_stale:'等待新的额度观测',window_expired:'额度周期已结束',budget_unknown:'暂无可确认的额度预算',evidence_sparse:'等待足够的实测样本',
 data_incomplete:'消费尚未完整采集或发布',price_unknown:'缺少适用参考价格',usage_structure_unknown:'近期 Token 使用结构不足',constraint_unknown:'必要窗口的容量待确认',
 budget_unlimited:'不限额余额无法换算固定容量',source_conflict:'额度来源存在冲突',official_rate_unknown:'缺少明确的官方扣费率',official_balance:'独立余额没有整窗容量',
};
export const capacityMethods:Record<string,string>={recent_calibration:'实测',official_rate:'官方费率',model_calibration:'实测',policy_reference:'官方政策参考',api_reference:'参考估算',reference_budget:'参考估算',confirmed_zero:'已确认耗尽',none:'待校准'};
function metric(value:CapacityMetric,money=false){return value.value===null?<span className="capacity-missing">{capacityReasons[value.reason]??'暂无法计算'}</span>:<span title={value.value}>{money?dollars(value.value):tokens(value.value)}</span>;}
function poolLabel(pool:string){return pool.startsWith('credits:')?'购买 Credits':pool.startsWith('agy.model:')?'模型自身额度':quotaLimitLabel(pool);}
function windowLabel(w:CapacityWindow){if(w.start_ms===0&&!w.window_minutes)return '模型额度窗';const minutes=w.window_minutes??(w.reset_ms-w.start_ms)/60000;return minutes===300?'5h':minutes===10080?'周窗':minutes>0&&minutes%60===0?`${minutes/60}h`:'额度窗';}
function MetricPair({money,token}:{money:CapacityMetric;token:CapacityMetric}){return money.value===null&&token.value===null?metric(money):<><strong>{metric(money,true)}</strong><span> · {metric(token)} Token</span></>;}
function EstimateBasis({window:w,model:m}:{window:CapacityWindow;model:CapacityScenario}){
 const basis=m.estimate.basis;
 if(!basis)return null;
 if(basis.source==='codex_astra_standard'){
  const href=sourceLink(basis.source_url??'');
  const baseline=w.models.find(candidate=>candidate.id===basis.baseline_model);
  return <div className="capacity-basis capacity-policy">
   假设两款模型都用 Standard，按 {baseline?.name??basis.baseline_model} 的 {basis.baseline_samples} 个实测区间估算，套餐内用量约为其 {basis.usage_factor} 倍。
   假定输入、缓存和输出占比与基线相同。实际速度档位未确认。此比例不适用于购买的 Credits，也不代表账号已获模型权限。
   {href&&<a href={href} target="_blank" rel="noopener noreferrer">官方说明</a>}
   <span className="capacity-policy-version">政策版本 {basis.version}</span>
  </div>;
 }
 return <div className="capacity-basis">{basis.source==='example_budget'?<>示例预算假设，非官方额度 · 按纯未缓存输入换算{basis.input_micros_per_million&&<> · 输入参考价 {dollars(basis.input_micros_per_million)}/百万 Token</>}</>:basis.source==='small_sample_ratio'?<>小样本费用比 · 同池 {w.evidence.intervals} 个完整区间 · 额度变化 {w.evidence.consumed_pp} 个百分点</>:<>同池实测预算 · 按已观测 Token 结构换算</>}</div>;
}
function ModelWindow({window:w,model:m}:{window:CapacityWindow;model:CapacityScenario}){
 const full=w.budget_unit==='subscription_percent';
 const policy=m.estimate.method==='policy_reference';
 return <div className="capacity-model-window">
  <div className="capacity-full"><span>{full?windowLabel(w):'余额的 API 等值'}</span><MetricPair money={full?m.estimate.full_api_micros:m.estimate.api_micros} token={full?m.estimate.full_tokens:m.estimate.tokens}/></div>
  <div className="capacity-model-meta"><Tag variant="filled" color={policy?'blue':undefined}>{capacityMethods[m.estimate.method]??'待校准'}</Tag>{m.multiplier&&<span title={`相对同账号、同池、同窗口的 ${w.baseline_model}`}>{m.multiplier}×</span>}{m.rate_pp_per_usd&&<span>{m.rate_pp_per_usd}%/$</span>}{full&&<span>本模型 {m.samples??0} 个区间</span>}{full&&w.window_minutes&&w.reset_ms===0&&<span>重置时间未提供</span>}</div>
  {full&&<div className="capacity-remaining">当前剩余 {m.estimate.tokens.value!==null||m.estimate.api_micros.value!==null?'≈ ':''}<MetricPair money={m.estimate.api_micros} token={m.estimate.tokens}/></div>}
  <EstimateBasis window={w} model={m}/>
 </div>;
}
export function CapacityContent({data}:{data:CapacityResponse}){
 const rows=new Map<string,{model:CapacityScenario;windows:{window:CapacityWindow;model:CapacityScenario}[]}>();
 for(const w of data.windows)for(const m of w.models){const key=`${w.pool}:${m.id}:${m.variant}`;const row=rows.get(key)??{model:m,windows:[]};row.windows.push({window:w,model:m});rows.set(key,row);}
 for(const row of rows.values())row.windows.sort((a,b)=>(a.window.window_minutes??Infinity)-(b.window.window_minutes??Infinity));
 return <section aria-label="模型额度容量预估" className="capacity-content">
  <Typography.Paragraph type="secondary" className="capacity-explanation">主数字为整窗 100% 额度的 API 等价值与 Token 容量，当前剩余容量列在下方。各模型是假设独占该额度的互斥情景，数值不可相加。</Typography.Paragraph>
  {!rows.size&&<div className="quiet-empty" role="status">暂无可预测模型；等待当前账号的模型目录及可信额度数据。</div>}
  {[...rows].map(([key,row])=><article className="capacity-model" key={key}>
   <div className="capacity-model-title"><strong>{row.model.name}</strong><span className="metric-note">{row.windows[0].window.pool_name??poolLabel(row.model.pool)}{row.model.variant&&` · ${row.model.variant}`}</span></div>
   <div className="capacity-model-windows">{row.windows.map(({window,model})=><ModelWindow key={window.window} window={window} model={model}/>)}</div>
  </article>)}
  <Collapse ghost size="small" items={[{key:'basis',label:'查看估算依据',children:<><p>实测与小样本费用比只使用同账号、同额度池和同一规则内的完整消费区间。模型实测不足时可按同池预算与参考价格换算。</p>{data.windows.some(w=>w.provider==='codex'&&w.budget_unit==='subscription_percent')&&<p>GPT-6.3 Astra 优先使用自身实测。仅当套餐适用且同一窗口有可信的 GPT-6.2 Astra 实测时，才能给出 Standard 政策参考，依据不足时等待校准。</p>}{data.windows.some(w=>w.models.some(m=>m.estimate.basis?.source==='example_budget'))&&<p>AGY 尚无可校准预算时，采用需求参考图的示例假设：5h 为 $150、周窗为 $600。这不是官方额度或套餐保证，也不按套餐倍数放大。Token 按纯未缓存输入情景估算；当前剩余使用该账号、该池、该窗口的最新剩余比例。同池实测条件满足后自动替换。</p>}<p>倍率只与同池、同窗口的实测基准比较；缺少基准时不显示倍率。API 等价值用于比较，不代表实际账单。</p><p>口径：中心已收到并核验的消费范围。参考价格 {Array.from(new Set(data.windows.map(w=>w.price_version))).join('、')} · 算法 {data.version} · 评估 {dateTime(data.evaluated_at_ms)}</p></>}]} />
 </section>;
}
export function QuotaCapacity({filter}:{filter:QuotaFilter}){
 const [open,setOpen]=useState(false);
 const supported=filter.provider==='codex'||filter.provider==='agy';
 const query=useFeedbackQuery({queryKey:['quota-capacity',filter],queryFn:({signal})=>getCapacity(filter,signal),enabled:open&&supported&&Boolean(filter.account_key),staleTime:15_000,refetchInterval:open?60_000:false,refetchIntervalInBackground:false});
 if(!supported||!filter.account_key)return null;
 return <Collapse className="quota-capacity" onChange={keys=>setOpen(keys.length>0)} items={[{key:'capacity',label:'模型额度容量预估',children:query.isPending?<LoadingState label="正在读取容量预估…"/>:query.error&&!query.data?<ErrorState error={query.error} retry={()=>void query.refetch()}/>:query.data?<CapacityContent data={query.data}/>:null}]} />;
}

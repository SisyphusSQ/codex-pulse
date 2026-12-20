import { useEffect, useState } from 'react';
import { Button, Input, Select } from 'antd';
import type { ListFilter } from '../api/records';
import { initialFilter, StatsFilters } from './StatsFilters';

export function initialListFilter():ListFilter{return {...initialFilter(),search:'',model:'',sort:'activity',direction:'desc',page:1,limit:25};}
export function sameRecordScope(a:ListFilter,b:ListFilter):boolean {
 return a.codex_role===b.codex_role&&a.search===b.search&&a.model===b.model&&a.provider===b.provider&&a.client_id===b.client_id&&a.start_date===b.start_date&&a.end_date_exclusive===b.end_date_exclusive&&a.time_zone===b.time_zone;
}
export function ListFilters({value,onChange,refresh,busy}:{value:ListFilter;onChange(v:ListFilter):void;refresh():void;busy:boolean}){
 return <StatsFilters value={value} onChange={v=>onChange({...value,...v,codex_role:v.provider==='codex'?value.codex_role:undefined,page:1})} refresh={refresh} busy={busy} />;
}
export function RecordSearchControls({value,onChange,showOrigin=false}:{showOrigin?:boolean;value:ListFilter;onChange(v:ListFilter):void}){
 const [search,setSearch]=useState(value.search),[model,setModel]=useState(value.model);
 useEffect(()=>{setSearch(value.search);setModel(value.model);},[value.search,value.model]);
 const change=(v:ListFilter)=>onChange({...v,page:1});
 function apply(){change({...value,search:search.trim(),model:model.trim()});}
 return <form className="record-search" onSubmit={event=>{event.preventDefault();apply();}}>
  {showOrigin && value.provider==='codex' && <Select
   aria-label="Codex 会话来源" value={value.codex_role || ''}
   options={[{value:'',label:'全部 Codex 来源'},{value:'main',label:'普通会话'},{value:'exec',label:'Exec'},{value:'fork',label:'Fork'},{value:'agent',label:'Agent 创建'},{value:'subagent',label:'子代理'}]}
   onChange={codex_role=>change({...value,codex_role})}
  />}
  <Input aria-label="搜索标题、Session ID 或项目名" placeholder="标题、Session ID 或项目名" maxLength={256} value={search} onChange={event=>setSearch(event.target.value)} /><div className="record-sort-controls"><Input aria-label="精确模型名称" placeholder="精确模型名称（可选）" maxLength={256} value={model} onChange={event=>setModel(event.target.value)} /><div className="record-sort"><Select aria-label="排序依据" value={value.sort} onChange={sort=>change({...value,sort})} options={[{value:'activity',label:'最近活动'},{value:'name',label:'名称'},{value:'tokens',label:'Token'},{value:'cost',label:'API 等价成本'}]} /><Select aria-label="排序方向" value={value.direction} onChange={direction=>change({...value,direction})} options={[{value:'desc',label:'降序'},{value:'asc',label:'升序'}]} /></div></div><Button htmlType="submit">应用搜索</Button></form>;
}

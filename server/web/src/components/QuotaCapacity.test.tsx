import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { CapacityContent } from './QuotaCapacity';
import { capacityFixture } from '../test/capacityFixture';

describe('capacity presentation',()=>{
 it('shows all mutually exclusive model scenarios and independent unknown values',()=>{
  render(<CapacityContent data={capacityFixture()}/>);
  expect(screen.getByText('GPT-6 Astra')).toBeInTheDocument();
  expect(screen.getByText('GPT-6.2 Sol')).toBeInTheDocument();
  expect(screen.getByText('GPT-6.2 Astra')).toBeInTheDocument();
  expect(screen.getByText(/数值不可相加/)).toBeInTheDocument();
  expect(screen.getAllByText('缺少适用参考价格')[0]).toBeInTheDocument();
  expect(screen.getByTitle('0')).toHaveTextContent('0');
  expect(screen.getByText('参考估算')).toBeInTheDocument();
  expect(screen.getByText('实测')).toBeInTheDocument();
 });
 it('preserves integer precision before formatting',()=>{
  const data=capacityFixture();data.windows[0].models[0].estimate.full_tokens={value:'900719925474099312345',reason:''};
  render(<CapacityContent data={data}/>);
  expect(screen.getByTitle('900719925474099312345')).toBeInTheDocument();
 });
 it('keeps short and weekly full capacities separate in one model row',()=>{
  const data=capacityFixture(),week=data.windows[0];
  const short={...week,window:'short',start_ms:week.evaluated_at_ms-60000,reset_ms:week.evaluated_at_ms-60000+300*60000,models:[{...week.models[0],estimate:{...week.models[0].estimate,full_api_micros:{value:'10000000',reason:''}}}]};
  data.windows=[short,{...week,models:[week.models[0]]}];
  render(<CapacityContent data={data}/>);
  expect(screen.getAllByText('GPT-6 Astra')).toHaveLength(1);
  expect(screen.getByText('5h')).toBeInTheDocument();
  expect(screen.getByText('周窗')).toBeInTheDocument();
  expect(screen.getByTitle('10000000')).toHaveTextContent('$10.00');
  expect(screen.getByTitle('40000000')).toHaveTextContent('$40.00');
 });

 it('shows the assumption and the exact input-price basis for AGY reference capacity',()=>{
  const data=capacityFixture(),w=data.windows[0],m=w.models[0];
  data.windows=[{...w,provider:'agy',pool:'agy.group:gemini',pool_name:'Gemini Models',window_minutes:300,start_ms:0,reset_ms:0,models:[{...m,pool:'agy.group:gemini',estimate:{...m.estimate,method:'reference_budget',basis:{source:'example_budget',version:'agy-example-budget-v1',token_basis:'uncached_input',full_api_micros:'150000000',input_micros_per_million:'4000000'}}}]}];
  render(<CapacityContent data={data}/>);
  expect(screen.getByText('Gemini Models')).toBeInTheDocument();
  expect(screen.getByText('5h')).toBeInTheDocument();
  expect(screen.getByText(/示例预算假设，非官方额度/)).toHaveTextContent('输入参考价 $4.00/百万 Token');
  expect(screen.getByText('参考估算')).toBeInTheDocument();
  expect(screen.getByText('重置时间未提供')).toBeInTheDocument();
 });

});

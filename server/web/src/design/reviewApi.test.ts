import {afterEach,describe,expect,it,vi} from 'vitest';
import {ApiClient,ApiError} from '../api/client';
import {installReviewApi} from './reviewApi';
import type {CapacityResponse} from '../api/quotas';

let restore:(()=>void)|undefined;
afterEach(()=>{restore?.();restore=undefined;vi.unstubAllGlobals();});
describe('Storybook synthetic API boundary',()=>{
 it('serves capacity inside the actual account module without crossing accounts or devices',async()=>{
  const network=vi.fn<typeof fetch>();vi.stubGlobal('fetch',network);
  restore=installReviewApi('current');const client=new ApiClient();
  const value=await client.get<CapacityResponse>('/api/v1/quotas/capacity',{provider:'codex',account_key:'account-one'});
  expect(value.windows.find(w=>w.budget_unit==='subscription_percent')?.recent.tokens.value).toBe('15000000');
  expect(value.windows.find(w=>w.window==='credits:codex')?.recent.method).toBe('official_rate');
  expect(value.windows.every(w=>w.account==='account-one')).toBe(true);
  for(const filter of [{provider:'codex',account_key:'account-two'},{provider:'agy',account_key:'account-one'},{provider:'codex',account_key:'account-one',client_id:'another-device'}]){
   expect((await client.get<CapacityResponse>('/api/v1/quotas/capacity',filter)).windows).toEqual([]);
  }
  expect(network).not.toHaveBeenCalled();
 });
 it('supports current session renewal and prevents unknown APIs reaching a real server',async()=>{
  const network=vi.fn<typeof fetch>();vi.stubGlobal('fetch',network);
  restore=installReviewApi('current');const client=new ApiClient();
  client.setSession(await client.session());expect((await client.renewSession()).purpose).toBe('admin');
  await expect(client.get('/api/v1/not-a-preview-route')).rejects.toMatchObject({status:501});
  expect(network).not.toHaveBeenCalled();
 });
 it('supports pairing and logout only inside story memory',async()=>{
  restore=installReviewApi('anonymous');const client=new ApiClient();
  await expect(client.session()).rejects.toBeInstanceOf(ApiError);
  client.setSession(await client.pair('SYNTHETIC-STORY-CODE'));expect((await client.session()).client_id).toBe('story-browser');
  await client.logout();await expect(client.session()).rejects.toMatchObject({status:401});
 });
 it('keeps empty annual statistics and record pages empty',async()=>{
  restore=installReviewApi('empty');const client=new ApiClient();
  const annual=await client.get<{heatmap_activity:{total_tokens:string|null};heatmap_totals:{cost_micro_usd:string|null}}>('/api/v1/statistics/annual');
  expect(annual.heatmap_activity.total_tokens).toBeNull();expect(annual.heatmap_totals.cost_micro_usd).toBeNull();
  for(const path of ['/api/v1/projects','/api/v1/sessions'])expect((await client.get<{items:unknown[]}>(path)).items).toEqual([]);
 });
 it('filters paid Credits with the selected account',async()=>{
  restore=installReviewApi('current');const client=new ApiClient();
  const value=await client.get<{paid_credits:unknown[]}>('/api/v1/quotas',{account_key:'account-two'});
  expect(value.paid_credits).toEqual([]);
 });
 it('serves per-window AGY model usage and respects provider filtering',async()=>{
  restore=installReviewApi('current');const client=new ApiClient();
  const quota=await client.get<{windows:Array<{key:string;provider:string;recorded_tokens:string|null}>}>('/api/v1/quotas',{provider:'agy',view:'summary'});
  const primary=quota.windows.find(w=>w.key==='agy:agy.gemini:primary');
  const expired=quota.windows.find(w=>w.key==='agy:agy.claude_gpt:secondary');
  expect(primary?.recorded_tokens).toBe('19840000');
  expect(expired?.recorded_tokens).toBeNull();
  const usage=await client.get<{recorded_tokens:string|null;models:Array<{name:string|null}>}>('/api/v1/quotas/model-usage',{account_key:'account-agy',window_key:'agy:agy.gemini:primary',provider:'agy'});
  expect(usage.recorded_tokens).toBe('19840000');
  expect(usage.models[0]?.name).toBe('Gemini 3.1 Pro (High)');
  await expect(client.get('/api/v1/quotas/model-usage',{account_key:'account-agy',window_key:'agy:agy.gemini:primary',provider:'codex'})).rejects.toMatchObject({status:404});
 });
});

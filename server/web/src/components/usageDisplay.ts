import type { Coverage, Decimal, Totals } from '../api/statistics';
import { dollars, integer, tokens } from '../format';

// OpenCode 只有结构化用量，不能用会话和调用数判断范围是否为空。
export const emptyUsage = (totals: Totals, coverage?: Coverage) =>
  totals.sessions === 0 && totals.invocations === 0 &&
  !coverage?.unknown_token_facts && !coverage?.unpriced_facts && !coverage?.untimed_facts &&
  [totals.total_tokens, totals.input_tokens, totals.output_tokens, totals.cached_tokens,
    totals.cache_write_tokens, totals.reasoning_tokens, totals.cost_micro_usd, totals.reported_charge_micro_usd].every(value => value == null);
export function usageDecimal(totals: Totals | undefined, field: 'total_tokens' | 'input_tokens' | 'output_tokens' | 'cost_micro_usd', coverage?: Coverage): Decimal {
  return totals ? totals[field] ?? (emptyUsage(totals, coverage) ? '0' : null) : '0';
}
export const usageTokens = (value: Decimal) => value === null ? '—' : tokens(value);
export const usageDollars = (value: Decimal) => value === null ? '—' : dollars(value);
export const usageInteger = (value: Decimal) => value === null ? '—' : integer(value);

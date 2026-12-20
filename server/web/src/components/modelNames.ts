// 只格式化公开目录中明确登记的型号。请求参数、统计维度和深链仍使用原始 ID。
// https://learn.chatgpt.com/docs/models
export const codexReferenceNames: ReadonlyMap<string, string> = new Map([
  'GPT-6.3 Astra', 'GPT-6.2 Astra', 'GPT-6.2 Sol', 'GPT-6.1 Terra', 'GPT-6.1 Sol',
  'GPT-6 Astra', 'GPT-6 Sol', 'GPT-6 Luna', 'GPT-5.6 Sol', 'GPT-5.6 Terra', 'GPT-5.6 Luna',
].map(name => [name.toLowerCase().replace(' ', '-'), name]));

const heliumNames: ReadonlyMap<string,string> = new Map([
  ['gemini-helium', 'Gemini Helium'],
  ['gemini-helium-high', 'Gemini Helium (High)'],
  ['gemini-helium-medium', 'Gemini Helium (Medium)'],
  ['gemini-helium-low', 'Gemini Helium (Low)'],
  ['gemini-helium-xhigh', 'Gemini Helium (XHigh)'],
]);

export function isHeliumTier(id: string) {
  return id !== 'gemini-helium' && heliumNames.has(id);
}

export function modelLabel(id: string) {
  return codexReferenceNames.get(id) ?? heliumNames.get(id) ?? id;
}

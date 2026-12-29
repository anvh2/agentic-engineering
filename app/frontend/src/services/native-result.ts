export interface NativeResult {
  /** The turn ended on the provider's usage or rate limit (runtime classification). */
  providerLimited?:boolean;
  output:string; error:string; sessionId?:string; sessionReused?:boolean; commands?:{name:string;description:string;hint?:string}[]; acpUsage?:{inputTokens:number;outputTokens:number;cachedReadTokens?:number;cachedWriteTokens?:number;totalTokens:number}; acpContext?:{used:number;size:number;cost?:{amount:number;currency:string};_meta?:Record<string,unknown>};
}

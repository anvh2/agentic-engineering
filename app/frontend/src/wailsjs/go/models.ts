export namespace acp {
	
	export class AvailableCommandInput {
	
	
	    static createFrom(source: any = {}) {
	        return new AvailableCommandInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	
	    }
	}
	export class AvailableCommand {
	    _meta?: Record<string, any>;
	    description: string;
	    input?: AvailableCommandInput;
	    name: string;
	
	    static createFrom(source: any = {}) {
	        return new AvailableCommand(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this._meta = source["_meta"];
	        this.description = source["description"];
	        this.input = this.convertValues(source["input"], AvailableCommandInput);
	        this.name = source["name"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class Cost {
	    amount: number;
	    currency: string;
	
	    static createFrom(source: any = {}) {
	        return new Cost(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.amount = source["amount"];
	        this.currency = source["currency"];
	    }
	}
	export class SessionUsageUpdate {
	    _meta?: Record<string, any>;
	    cost?: Cost;
	    sessionUpdate: string;
	    size: number;
	    used: number;
	
	    static createFrom(source: any = {}) {
	        return new SessionUsageUpdate(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this._meta = source["_meta"];
	        this.cost = this.convertValues(source["cost"], Cost);
	        this.sessionUpdate = source["sessionUpdate"];
	        this.size = source["size"];
	        this.used = source["used"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class UnstructuredCommandInput {
	    _meta?: Record<string, any>;
	    hint: string;
	
	    static createFrom(source: any = {}) {
	        return new UnstructuredCommandInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this._meta = source["_meta"];
	        this.hint = source["hint"];
	    }
	}
	export class Usage {
	    cachedReadTokens?: number;
	    cachedWriteTokens?: number;
	    inputTokens: number;
	    outputTokens: number;
	    thoughtTokens?: number;
	    totalTokens: number;
	
	    static createFrom(source: any = {}) {
	        return new Usage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.cachedReadTokens = source["cachedReadTokens"];
	        this.cachedWriteTokens = source["cachedWriteTokens"];
	        this.inputTokens = source["inputTokens"];
	        this.outputTokens = source["outputTokens"];
	        this.thoughtTokens = source["thoughtTokens"];
	        this.totalTokens = source["totalTokens"];
	    }
	}

}

export namespace acpclient {
	
	export class DecisionAnswer {
	    action: string;
	    values?: Record<string, Array<string>>;
	
	    static createFrom(source: any = {}) {
	        return new DecisionAnswer(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.action = source["action"];
	        this.values = source["values"];
	    }
	}

}

export namespace agent {
	
	export class ClaudeContext {
	    autoMemoryEnabled?: boolean;
	    disableClaudeAiConnectors?: boolean;
	    skillListingMaxDescChars?: number;
	    skillListingBudgetFraction?: number;
	
	    static createFrom(source: any = {}) {
	        return new ClaudeContext(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.autoMemoryEnabled = source["autoMemoryEnabled"];
	        this.disableClaudeAiConnectors = source["disableClaudeAiConnectors"];
	        this.skillListingMaxDescChars = source["skillListingMaxDescChars"];
	        this.skillListingBudgetFraction = source["skillListingBudgetFraction"];
	    }
	}
	export class FixedChange {
	    label: string;
	    detail: string;
	    reason: string;
	    scope: string;
	
	    static createFrom(source: any = {}) {
	        return new FixedChange(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.label = source["label"];
	        this.detail = source["detail"];
	        this.reason = source["reason"];
	        this.scope = source["scope"];
	    }
	}
	export class NativeLaunch {
	    skillOverrides?: Record<string, string>;
	    alwaysLoadCollaborationTools?: boolean;
	    codexConfig?: string[];
	    isolation?: string;
	    context?: ClaudeContext;
	    disallowedTools?: string[];
	
	    static createFrom(source: any = {}) {
	        return new NativeLaunch(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.skillOverrides = source["skillOverrides"];
	        this.alwaysLoadCollaborationTools = source["alwaysLoadCollaborationTools"];
	        this.codexConfig = source["codexConfig"];
	        this.isolation = source["isolation"];
	        this.context = this.convertValues(source["context"], ClaudeContext);
	        this.disallowedTools = source["disallowedTools"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class LeverState {
	    id: string;
	    label: string;
	    native: string;
	    antra: string;
	    mechanism: string;
	    reason: string;
	    impact: string;
	    limitation: string;
	    applied: boolean;
	
	    static createFrom(source: any = {}) {
	        return new LeverState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.label = source["label"];
	        this.native = source["native"];
	        this.antra = source["antra"];
	        this.mechanism = source["mechanism"];
	        this.reason = source["reason"];
	        this.impact = source["impact"];
	        this.limitation = source["limitation"];
	        this.applied = source["applied"];
	    }
	}
	export class HarnessSettingsView {
	    kind: string;
	    label: string;
	    mode: string;
	    selectable: boolean;
	    levers: LeverState[];
	    fixed: FixedChange[];
	    effective: NativeLaunch;
	    fingerprint: string;
	    requireExclusions: boolean;
	    inlineChatKnowledge: boolean;
	    note?: string;
	
	    static createFrom(source: any = {}) {
	        return new HarnessSettingsView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.label = source["label"];
	        this.mode = source["mode"];
	        this.selectable = source["selectable"];
	        this.levers = this.convertValues(source["levers"], LeverState);
	        this.fixed = this.convertValues(source["fixed"], FixedChange);
	        this.effective = this.convertValues(source["effective"], NativeLaunch);
	        this.fingerprint = source["fingerprint"];
	        this.requireExclusions = source["requireExclusions"];
	        this.inlineChatKnowledge = source["inlineChatKnowledge"];
	        this.note = source["note"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	

}

export namespace collaboration {
	
	export class Attempt {
	    number: number;
	    messages: number;
	    last_message_id: number;
	
	    static createFrom(source: any = {}) {
	        return new Attempt(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.number = source["number"];
	        this.messages = source["messages"];
	        this.last_message_id = source["last_message_id"];
	    }
	}
	export class ChatAttachment {
	    name: string;
	    mime_type: string;
	    data: string;
	
	    static createFrom(source: any = {}) {
	        return new ChatAttachment(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.mime_type = source["mime_type"];
	        this.data = source["data"];
	    }
	}
	export class ChatConversation {
	    agent_id: number;
	    harness: string;
	    project_id: number;
	    conversation_id?: number;
	    title?: string;
	    archived?: boolean;
	    repository_dir: string;
	    latest_session?: models.LatestSession;
	    messages: models.Message[];
	
	    static createFrom(source: any = {}) {
	        return new ChatConversation(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.agent_id = source["agent_id"];
	        this.harness = source["harness"];
	        this.project_id = source["project_id"];
	        this.conversation_id = source["conversation_id"];
	        this.title = source["title"];
	        this.archived = source["archived"];
	        this.repository_dir = source["repository_dir"];
	        this.latest_session = this.convertValues(source["latest_session"], models.LatestSession);
	        this.messages = this.convertValues(source["messages"], models.Message);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ChatKey {
	    agent_id: number;
	    harness: string;
	    project_id: number;
	    conversation_id?: number;
	
	    static createFrom(source: any = {}) {
	        return new ChatKey(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.agent_id = source["agent_id"];
	        this.harness = source["harness"];
	        this.project_id = source["project_id"];
	        this.conversation_id = source["conversation_id"];
	    }
	}
	export class ChatResult {
	    output: string;
	    error: string;
	    run_id?: string;
	    estimated_context_tokens?: number;
	    knowledge_events?: knowledge.KnowledgeTraceEvent[];
	    session_id?: string;
	    session_reused?: boolean;
	    session_resumed?: boolean;
	    commands: acp.AvailableCommand[];
	    acp_usage?: acp.Usage;
	    acp_context?: acp.SessionUsageUpdate;
	    peak_context_tokens?: number;
	    provider_limited?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ChatResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.output = source["output"];
	        this.error = source["error"];
	        this.run_id = source["run_id"];
	        this.estimated_context_tokens = source["estimated_context_tokens"];
	        this.knowledge_events = this.convertValues(source["knowledge_events"], knowledge.KnowledgeTraceEvent);
	        this.session_id = source["session_id"];
	        this.session_reused = source["session_reused"];
	        this.session_resumed = source["session_resumed"];
	        this.commands = this.convertValues(source["commands"], acp.AvailableCommand);
	        this.acp_usage = this.convertValues(source["acp_usage"], acp.Usage);
	        this.acp_context = this.convertValues(source["acp_context"], acp.SessionUsageUpdate);
	        this.peak_context_tokens = source["peak_context_tokens"];
	        this.provider_limited = source["provider_limited"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ChatUsageRow {
	    harness: string;
	    replies: number;
	    token_replies: number;
	    input: number;
	    cache_read: number;
	    cache_write: number;
	    output: number;
	    cost_replies: number;
	    cost_micro_usd: number;
	
	    static createFrom(source: any = {}) {
	        return new ChatUsageRow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.harness = source["harness"];
	        this.replies = source["replies"];
	        this.token_replies = source["token_replies"];
	        this.input = source["input"];
	        this.cache_read = source["cache_read"];
	        this.cache_write = source["cache_write"];
	        this.output = source["output"];
	        this.cost_replies = source["cost_replies"];
	        this.cost_micro_usd = source["cost_micro_usd"];
	    }
	}
	export class ChatUsageSummary {
	    providers: ChatUsageRow[];
	    unrecorded: number;
	
	    static createFrom(source: any = {}) {
	        return new ChatUsageSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.providers = this.convertValues(source["providers"], ChatUsageRow);
	        this.unrecorded = source["unrecorded"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Message {
	    id: number;
	    conversation_id: number;
	    execution_id?: number;
	    attempt_id?: number;
	    turn_id?: number;
	    key?: string;
	    checksum?: string;
	    type: string;
	    verdict?: string;
	    sender_type: string;
	    sender: string;
	    recipient?: string;
	    content: string;
	    metadata: models.MessageMetadata;
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    updated_at: any;
	    attempt_number: number;
	    sender_name?: string;
	    sender_harness?: string;
	    sender_duty?: string;
	
	    static createFrom(source: any = {}) {
	        return new Message(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.conversation_id = source["conversation_id"];
	        this.execution_id = source["execution_id"];
	        this.attempt_id = source["attempt_id"];
	        this.turn_id = source["turn_id"];
	        this.key = source["key"];
	        this.checksum = source["checksum"];
	        this.type = source["type"];
	        this.verdict = source["verdict"];
	        this.sender_type = source["sender_type"];
	        this.sender = source["sender"];
	        this.recipient = source["recipient"];
	        this.content = source["content"];
	        this.metadata = this.convertValues(source["metadata"], models.MessageMetadata);
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
	        this.attempt_number = source["attempt_number"];
	        this.sender_name = source["sender_name"];
	        this.sender_harness = source["sender_harness"];
	        this.sender_duty = source["sender_duty"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ConversationPage {
	    issue_id: number;
	    attempt_number: number;
	    attempts: Attempt[];
	    messages: Message[];
	    has_more: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ConversationPage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.issue_id = source["issue_id"];
	        this.attempt_number = source["attempt_number"];
	        this.attempts = this.convertValues(source["attempts"], Attempt);
	        this.messages = this.convertValues(source["messages"], Message);
	        this.has_more = source["has_more"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ConversationSummary {
	    id: number;
	    agent_id: number;
	    project_id: number;
	    title: string;
	    archived: boolean;
	    messages: number;
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    updated_at: any;
	
	    static createFrom(source: any = {}) {
	        return new ConversationSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.agent_id = source["agent_id"];
	        this.project_id = source["project_id"];
	        this.title = source["title"];
	        this.archived = source["archived"];
	        this.messages = source["messages"];
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace configuration {
	
	export class Layer {
	    state: string;
	    diagnostic: string;
	    kind: string;
	    retryable: boolean;
	    version: string;
	    done: number;
	    total: number;
	    action: string;
	    notice: string;
	
	    static createFrom(source: any = {}) {
	        return new Layer(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.state = source["state"];
	        this.diagnostic = source["diagnostic"];
	        this.kind = source["kind"];
	        this.retryable = source["retryable"];
	        this.version = source["version"];
	        this.done = source["done"];
	        this.total = source["total"];
	        this.action = source["action"];
	        this.notice = source["notice"];
	    }
	}
	export class ModelOption {
	    value: string;
	    label: string;
	    description: string;
	
	    static createFrom(source: any = {}) {
	        return new ModelOption(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.value = source["value"];
	        this.label = source["label"];
	        this.description = source["description"];
	    }
	}
	export class Runtime {
	    ready: boolean;
	    adapter: Layer;
	    protocol: Layer;
	    execution: Layer;
	
	    static createFrom(source: any = {}) {
	        return new Runtime(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ready = source["ready"];
	        this.adapter = this.convertValues(source["adapter"], Layer);
	        this.protocol = this.convertValues(source["protocol"], Layer);
	        this.execution = this.convertValues(source["execution"], Layer);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Status {
	    name: string;
	    path: string;
	    version: string;
	    authentication: string;
	    state: string;
	    diagnostic: string;
	    runtime: Runtime;
	
	    static createFrom(source: any = {}) {
	        return new Status(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.path = source["path"];
	        this.version = source["version"];
	        this.authentication = source["authentication"];
	        this.state = source["state"];
	        this.diagnostic = source["diagnostic"];
	        this.runtime = this.convertValues(source["runtime"], Runtime);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace delivery {
	
	export class Event {
	    id: number;
	    delivery_id: number;
	    delivery_repository_id?: number;
	    kind: string;
	    actor: string;
	    summary: string;
	    // Go type: time
	    created_at: any;
	    repository_path?: string;
	
	    static createFrom(source: any = {}) {
	        return new Event(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.delivery_id = source["delivery_id"];
	        this.delivery_repository_id = source["delivery_repository_id"];
	        this.kind = source["kind"];
	        this.actor = source["actor"];
	        this.summary = source["summary"];
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.repository_path = source["repository_path"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class PlanRepository {
	    path: string;
	    target_branch: string;
	    delivery_branch: string;
	
	    static createFrom(source: any = {}) {
	        return new PlanRepository(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.target_branch = source["target_branch"];
	        this.delivery_branch = source["delivery_branch"];
	    }
	}
	export class PlanView {
	    revision: string;
	    policy: string;
	    repositories: PlanRepository[];
	    blockers: string[];
	
	    static createFrom(source: any = {}) {
	        return new PlanView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.revision = source["revision"];
	        this.policy = source["policy"];
	        this.repositories = this.convertValues(source["repositories"], PlanRepository);
	        this.blockers = source["blockers"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class PullRequestStatus {
	    repository_id: number;
	    number: number;
	    url: string;
	    state: string;
	    draft: boolean;
	    head: string;
	    head_moved: boolean;
	    ci: string;
	    approvals: string;
	    protection: string;
	    detail?: string;
	    // Go type: time
	    checked_at: any;
	
	    static createFrom(source: any = {}) {
	        return new PullRequestStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.repository_id = source["repository_id"];
	        this.number = source["number"];
	        this.url = source["url"];
	        this.state = source["state"];
	        this.draft = source["draft"];
	        this.head = source["head"];
	        this.head_moved = source["head_moved"];
	        this.ci = source["ci"];
	        this.approvals = source["approvals"];
	        this.protection = source["protection"];
	        this.detail = source["detail"];
	        this.checked_at = this.convertValues(source["checked_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class RepositoryState {
	    id: number;
	    delivery_id: number;
	    repository_id: number;
	    status: string;
	    path: string;
	    base_commit: string;
	    snapshot_commit: string;
	    patch_checksum: string;
	    target_branch: string;
	    delivery_branch: string;
	    version: number;
	    // Go type: models
	    metadata: any;
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    updated_at: any;
	    // Go type: time
	    completed_at?: any;
	    name: string;
	    commit?: string;
	    patch_path?: string;
	    pull_request_url?: string;
	    pull_request_head?: string;
	    retry_allowed: boolean;
	
	    static createFrom(source: any = {}) {
	        return new RepositoryState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.delivery_id = source["delivery_id"];
	        this.repository_id = source["repository_id"];
	        this.status = source["status"];
	        this.path = source["path"];
	        this.base_commit = source["base_commit"];
	        this.snapshot_commit = source["snapshot_commit"];
	        this.patch_checksum = source["patch_checksum"];
	        this.target_branch = source["target_branch"];
	        this.delivery_branch = source["delivery_branch"];
	        this.version = source["version"];
	        this.metadata = this.convertValues(source["metadata"], null);
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
	        this.completed_at = this.convertValues(source["completed_at"], null);
	        this.name = source["name"];
	        this.commit = source["commit"];
	        this.patch_path = source["patch_path"];
	        this.pull_request_url = source["pull_request_url"];
	        this.pull_request_head = source["pull_request_head"];
	        this.retry_allowed = source["retry_allowed"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class View {
	    id: number;
	    attempt_id: number;
	    policy: string;
	    status: string;
	    remote_authorized: boolean;
	    plan_revision: string;
	    version: number;
	    subject: string;
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    completed_at?: any;
	    // Go type: time
	    updated_at: any;
	    issue_id: number;
	    project_id: number;
	    attempt_number: number;
	    repositories: RepositoryState[];
	    events: Event[];
	
	    static createFrom(source: any = {}) {
	        return new View(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.attempt_id = source["attempt_id"];
	        this.policy = source["policy"];
	        this.status = source["status"];
	        this.remote_authorized = source["remote_authorized"];
	        this.plan_revision = source["plan_revision"];
	        this.version = source["version"];
	        this.subject = source["subject"];
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.completed_at = this.convertValues(source["completed_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
	        this.issue_id = source["issue_id"];
	        this.project_id = source["project_id"];
	        this.attempt_number = source["attempt_number"];
	        this.repositories = this.convertValues(source["repositories"], RepositoryState);
	        this.events = this.convertValues(source["events"], Event);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace desktop {
	
	export class GitInit {
	    root: string;
	    files: number;
	    excluded: string[];
	
	    static createFrom(source: any = {}) {
	        return new GitInit(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.root = source["root"];
	        this.files = source["files"];
	        this.excluded = source["excluded"];
	    }
	}
	export class FolderScan {
	    repositories: string[];
	    enclosing: string;
	    skipped: string[];
	    truncated: boolean;
	    uncommitted: GitInit[];
	
	    static createFrom(source: any = {}) {
	        return new FolderScan(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.repositories = source["repositories"];
	        this.enclosing = source["enclosing"];
	        this.skipped = source["skipped"];
	        this.truncated = source["truncated"];
	        this.uncommitted = this.convertValues(source["uncommitted"], GitInit);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class GitRef {
	    name: string;
	    kind: string;
	
	    static createFrom(source: any = {}) {
	        return new GitRef(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.kind = source["kind"];
	    }
	}
	export class MachineTool {
	    name: string;
	    path: string;
	
	    static createFrom(source: any = {}) {
	        return new MachineTool(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.path = source["path"];
	    }
	}
	export class SourceSync {
	    source: models.KnowledgeSource;
	    roles: team.RoleSyncResult;
	
	    static createFrom(source: any = {}) {
	        return new SourceSync(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.source = this.convertValues(source["source"], models.KnowledgeSource);
	        this.roles = this.convertValues(source["roles"], team.RoleSyncResult);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class WorkspaceEntry {
	    name: string;
	    path: string;
	    directory: boolean;
	    size: number;
	
	    static createFrom(source: any = {}) {
	        return new WorkspaceEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.path = source["path"];
	        this.directory = source["directory"];
	        this.size = source["size"];
	    }
	}
	export class WorkspaceDirectory {
	    path: string;
	    entries: WorkspaceEntry[];
	    truncated: boolean;
	
	    static createFrom(source: any = {}) {
	        return new WorkspaceDirectory(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.entries = this.convertValues(source["entries"], WorkspaceEntry);
	        this.truncated = source["truncated"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class WorkspaceFile {
	    path: string;
	    content: string;
	    size: number;
	    image_mime?: string;
	    image_base64?: string;
	
	    static createFrom(source: any = {}) {
	        return new WorkspaceFile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.content = source["content"];
	        this.size = source["size"];
	        this.image_mime = source["image_mime"];
	        this.image_base64 = source["image_base64"];
	    }
	}
	export class WorkspaceFileIndex {
	    paths: string[];
	    truncated: boolean;
	
	    static createFrom(source: any = {}) {
	        return new WorkspaceFileIndex(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.paths = source["paths"];
	        this.truncated = source["truncated"];
	    }
	}
	export class WorkspaceHeadFile {
	    path: string;
	    content: string;
	    size: number;
	    exists: boolean;
	
	    static createFrom(source: any = {}) {
	        return new WorkspaceHeadFile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.content = source["content"];
	        this.size = source["size"];
	        this.exists = source["exists"];
	    }
	}
	export class WorkspaceTarget {
	    project_id: number;
	    repository_id: number;
	    issue_id: number;
	    attempt: number;
	
	    static createFrom(source: any = {}) {
	        return new WorkspaceTarget(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.project_id = source["project_id"];
	        this.repository_id = source["repository_id"];
	        this.issue_id = source["issue_id"];
	        this.attempt = source["attempt"];
	    }
	}

}

export namespace document {
	
	export class Conversation {
	    id: number;
	    agent_id: number;
	    project_id: number;
	    title: string;
	    agent_name: string;
	    agent_harness: string;
	    revision: number;
	    // Go type: time
	    created_at: any;
	    archived?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Conversation(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.agent_id = source["agent_id"];
	        this.project_id = source["project_id"];
	        this.title = source["title"];
	        this.agent_name = source["agent_name"];
	        this.agent_harness = source["agent_harness"];
	        this.revision = source["revision"];
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.archived = source["archived"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Issue {
	    id: number;
	    key: string;
	    title: string;
	    status: string;
	    revision: number;
	    depends_on: string[];
	
	    static createFrom(source: any = {}) {
	        return new Issue(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.key = source["key"];
	        this.title = source["title"];
	        this.status = source["status"];
	        this.revision = source["revision"];
	        this.depends_on = source["depends_on"];
	    }
	}
	export class Revision {
	    uid: string;
	    number: number;
	    base: number;
	    title: string;
	    content?: string;
	    content_sha256: string;
	    author: string;
	    actor: string;
	    note: string;
	    // Go type: time
	    approved_at?: any;
	    approved_by: string;
	    // Go type: time
	    created_at: any;
	    subject: models.ReportSubject;
	    impact: string;
	
	    static createFrom(source: any = {}) {
	        return new Revision(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.uid = source["uid"];
	        this.number = source["number"];
	        this.base = source["base"];
	        this.title = source["title"];
	        this.content = source["content"];
	        this.content_sha256 = source["content_sha256"];
	        this.author = source["author"];
	        this.actor = source["actor"];
	        this.note = source["note"];
	        this.approved_at = this.convertValues(source["approved_at"], null);
	        this.approved_by = source["approved_by"];
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.subject = this.convertValues(source["subject"], models.ReportSubject);
	        this.impact = source["impact"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Document {
	    id: number;
	    uid: string;
	    key: string;
	    project_id: number;
	    type: string;
	    title: string;
	    revision: number;
	    approved_revision: number;
	    conversation_id?: number;
	    objective_id?: number;
	    plan_id?: number;
	    supersedes_id?: number;
	    author: string;
	    version: number;
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    updated_at: any;
	    project_key: string;
	    plan_key?: string;
	    objective_key?: string;
	    supersedes?: string;
	    superseded_by?: string;
	    snippet?: string;
	    shown: Revision;
	    revisions: Revision[];
	    issues: Issue[];
	    conversations: Conversation[];
	    sync: string;
	
	    static createFrom(source: any = {}) {
	        return new Document(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.uid = source["uid"];
	        this.key = source["key"];
	        this.project_id = source["project_id"];
	        this.type = source["type"];
	        this.title = source["title"];
	        this.revision = source["revision"];
	        this.approved_revision = source["approved_revision"];
	        this.conversation_id = source["conversation_id"];
	        this.objective_id = source["objective_id"];
	        this.plan_id = source["plan_id"];
	        this.supersedes_id = source["supersedes_id"];
	        this.author = source["author"];
	        this.version = source["version"];
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
	        this.project_key = source["project_key"];
	        this.plan_key = source["plan_key"];
	        this.objective_key = source["objective_key"];
	        this.supersedes = source["supersedes"];
	        this.superseded_by = source["superseded_by"];
	        this.snippet = source["snippet"];
	        this.shown = this.convertValues(source["shown"], Revision);
	        this.revisions = this.convertValues(source["revisions"], Revision);
	        this.issues = this.convertValues(source["issues"], Issue);
	        this.conversations = this.convertValues(source["conversations"], Conversation);
	        this.sync = source["sync"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Evidence {
	    id: number;
	    uid: string;
	    project_id: number;
	    document_id: number;
	    number: number;
	    kind: string;
	    provenance: string;
	    recorded_by: string;
	    role: string;
	    repository_id?: number;
	    commit_sha: string;
	    dirty: boolean;
	    summary: string;
	    // Go type: models
	    detail: any;
	    output: string;
	    image_mime: string;
	    image_sha256: string;
	    // Go type: time
	    created_at: any;
	    key: string;
	    plan: string;
	    repository?: string;
	    has_image?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Evidence(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.uid = source["uid"];
	        this.project_id = source["project_id"];
	        this.document_id = source["document_id"];
	        this.number = source["number"];
	        this.kind = source["kind"];
	        this.provenance = source["provenance"];
	        this.recorded_by = source["recorded_by"];
	        this.role = source["role"];
	        this.repository_id = source["repository_id"];
	        this.commit_sha = source["commit_sha"];
	        this.dirty = source["dirty"];
	        this.summary = source["summary"];
	        this.detail = this.convertValues(source["detail"], null);
	        this.output = source["output"];
	        this.image_mime = source["image_mime"];
	        this.image_sha256 = source["image_sha256"];
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.key = source["key"];
	        this.plan = source["plan"];
	        this.repository = source["repository"];
	        this.has_image = source["has_image"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	export class Shown {
	    id: number;
	    uid: string;
	    key: string;
	    project_id: number;
	    type: string;
	    title: string;
	    revision: number;
	    approved_revision: number;
	    conversation_id?: number;
	    objective_id?: number;
	    plan_id?: number;
	    supersedes_id?: number;
	    author: string;
	    version: number;
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    updated_at: any;
	    project_key: string;
	    plan_key?: string;
	    objective_key?: string;
	    supersedes?: string;
	    superseded_by?: string;
	    snippet?: string;
	    shown: Revision;
	    // Go type: time
	    at: any;
	
	    static createFrom(source: any = {}) {
	        return new Shown(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.uid = source["uid"];
	        this.key = source["key"];
	        this.project_id = source["project_id"];
	        this.type = source["type"];
	        this.title = source["title"];
	        this.revision = source["revision"];
	        this.approved_revision = source["approved_revision"];
	        this.conversation_id = source["conversation_id"];
	        this.objective_id = source["objective_id"];
	        this.plan_id = source["plan_id"];
	        this.supersedes_id = source["supersedes_id"];
	        this.author = source["author"];
	        this.version = source["version"];
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
	        this.project_key = source["project_key"];
	        this.plan_key = source["plan_key"];
	        this.objective_key = source["objective_key"];
	        this.supersedes = source["supersedes"];
	        this.superseded_by = source["superseded_by"];
	        this.snippet = source["snippet"];
	        this.shown = this.convertValues(source["shown"], Revision);
	        this.at = this.convertValues(source["at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Summary {
	    id: number;
	    uid: string;
	    key: string;
	    project_id: number;
	    type: string;
	    title: string;
	    revision: number;
	    approved_revision: number;
	    conversation_id?: number;
	    objective_id?: number;
	    plan_id?: number;
	    supersedes_id?: number;
	    author: string;
	    version: number;
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    updated_at: any;
	    project_key: string;
	    plan_key?: string;
	    objective_key?: string;
	    supersedes?: string;
	    superseded_by?: string;
	    snippet?: string;
	
	    static createFrom(source: any = {}) {
	        return new Summary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.uid = source["uid"];
	        this.key = source["key"];
	        this.project_id = source["project_id"];
	        this.type = source["type"];
	        this.title = source["title"];
	        this.revision = source["revision"];
	        this.approved_revision = source["approved_revision"];
	        this.conversation_id = source["conversation_id"];
	        this.objective_id = source["objective_id"];
	        this.plan_id = source["plan_id"];
	        this.supersedes_id = source["supersedes_id"];
	        this.author = source["author"];
	        this.version = source["version"];
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
	        this.project_key = source["project_key"];
	        this.plan_key = source["plan_key"];
	        this.objective_key = source["objective_key"];
	        this.supersedes = source["supersedes"];
	        this.superseded_by = source["superseded_by"];
	        this.snippet = source["snippet"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Template {
	    type: string;
	    name: string;
	    content: string;
	    custom: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Template(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.type = source["type"];
	        this.name = source["name"];
	        this.content = source["content"];
	        this.custom = source["custom"];
	    }
	}

}

export namespace execution {
	
	export class AgentRef {
	    id: number;
	    name: string;
	    username: string;
	    role: string;
	    harness: string;
	    model: string;
	    duty: string;
	
	    static createFrom(source: any = {}) {
	        return new AgentRef(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.username = source["username"];
	        this.role = source["role"];
	        this.harness = source["harness"];
	        this.model = source["model"];
	        this.duty = source["duty"];
	    }
	}
	export class PurposeCount {
	    purpose: string;
	    turns: number;
	
	    static createFrom(source: any = {}) {
	        return new PurposeCount(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.purpose = source["purpose"];
	        this.turns = source["turns"];
	    }
	}
	export class Aggregate {
	    turns: number;
	    purposes: PurposeCount[];
	    finished: number;
	    reported: number;
	    input: number;
	    cache_read: number;
	    cache_write: number;
	    output: number;
	
	    static createFrom(source: any = {}) {
	        return new Aggregate(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.turns = source["turns"];
	        this.purposes = this.convertValues(source["purposes"], PurposeCount);
	        this.finished = source["finished"];
	        this.reported = source["reported"];
	        this.input = source["input"];
	        this.cache_read = source["cache_read"];
	        this.cache_write = source["cache_write"];
	        this.output = source["output"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Check {
	    command: string;
	    result: string;
	    exit_code?: number;
	    stale?: boolean;
	    test: boolean;
	    duty: string;
	    turn_id: number;
	
	    static createFrom(source: any = {}) {
	        return new Check(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.command = source["command"];
	        this.result = source["result"];
	        this.exit_code = source["exit_code"];
	        this.stale = source["stale"];
	        this.test = source["test"];
	        this.duty = source["duty"];
	        this.turn_id = source["turn_id"];
	    }
	}
	export class Command {
	    turn_id: number;
	    duty: string;
	    agent_name: string;
	    command: string;
	    exit_code?: number;
	    failed: boolean;
	    succeeded: boolean;
	    background: boolean;
	    test: boolean;
	    output: string;
	    source?: string;
	    batch_index?: number;
	    batch_size?: number;
	
	    static createFrom(source: any = {}) {
	        return new Command(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.turn_id = source["turn_id"];
	        this.duty = source["duty"];
	        this.agent_name = source["agent_name"];
	        this.command = source["command"];
	        this.exit_code = source["exit_code"];
	        this.failed = source["failed"];
	        this.succeeded = source["succeeded"];
	        this.background = source["background"];
	        this.test = source["test"];
	        this.output = source["output"];
	        this.source = source["source"];
	        this.batch_index = source["batch_index"];
	        this.batch_size = source["batch_size"];
	    }
	}
	export class CommentResult {
	    disposition: string;
	    recipients: string[];
	
	    static createFrom(source: any = {}) {
	        return new CommentResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.disposition = source["disposition"];
	        this.recipients = source["recipients"];
	    }
	}
	export class DeliveryChoice {
	    policy: string;
	    plan_revision: string;
	    remote_authorized: boolean;
	
	    static createFrom(source: any = {}) {
	        return new DeliveryChoice(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.policy = source["policy"];
	        this.plan_revision = source["plan_revision"];
	        this.remote_authorized = source["remote_authorized"];
	    }
	}
	export class Metrics {
	    current: Aggregate;
	    historical: Aggregate;
	
	    static createFrom(source: any = {}) {
	        return new Metrics(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.current = this.convertValues(source["current"], Aggregate);
	        this.historical = this.convertValues(source["historical"], Aggregate);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Verification {
	    tests: string;
	    checks: Check[];
	    unobserved?: string[];
	    incomplete?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Verification(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.tests = source["tests"];
	        this.checks = this.convertValues(source["checks"], Check);
	        this.unobserved = source["unobserved"];
	        this.incomplete = source["incomplete"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Turn {
	    id: number;
	    session_id: number;
	    attempt_id: number;
	    trigger: string;
	    status: string;
	    prompt: string;
	    final_text: string;
	    // Go type: models
	    metadata: any;
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    updated_at: any;
	    // Go type: time
	    ended_at?: any;
	    participant: models.ExecutionParticipant;
	    native_session_id: string;
	    attempt_number: number;
	    usage: models.Usage[];
	
	    static createFrom(source: any = {}) {
	        return new Turn(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.session_id = source["session_id"];
	        this.attempt_id = source["attempt_id"];
	        this.trigger = source["trigger"];
	        this.status = source["status"];
	        this.prompt = source["prompt"];
	        this.final_text = source["final_text"];
	        this.metadata = this.convertValues(source["metadata"], null);
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
	        this.ended_at = this.convertValues(source["ended_at"], null);
	        this.participant = this.convertValues(source["participant"], models.ExecutionParticipant);
	        this.native_session_id = source["native_session_id"];
	        this.attempt_number = source["attempt_number"];
	        this.usage = this.convertValues(source["usage"], models.Usage);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class RepositoryState {
	    checkout: models.ExecutionRepository;
	    name: string;
	    path: string;
	    patch?: string;
	    assignee_dir: string;
	    delivery?: string;
	
	    static createFrom(source: any = {}) {
	        return new RepositoryState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.checkout = this.convertValues(source["checkout"], models.ExecutionRepository);
	        this.name = source["name"];
	        this.path = source["path"];
	        this.patch = source["patch"];
	        this.assignee_dir = source["assignee_dir"];
	        this.delivery = source["delivery"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Execution {
	    id: number;
	    issue_id: number;
	    phase: string;
	    version: number;
	    // Go type: models
	    metadata: any;
	    // Go type: time
	    accepted_at?: any;
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    updated_at: any;
	    issue_key: string;
	    project_id: number;
	    title: string;
	    attempt: number;
	    active: boolean;
	    max_review_rounds: number;
	    attempts_left: number;
	    pending_comments: number;
	    assignee: AgentRef;
	    reviewer: AgentRef;
	    repositories: RepositoryState[];
	    runs: Turn[];
	    commands: Command[];
	    verification: Verification;
	    metrics: Metrics;
	
	    static createFrom(source: any = {}) {
	        return new Execution(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.issue_id = source["issue_id"];
	        this.phase = source["phase"];
	        this.version = source["version"];
	        this.metadata = this.convertValues(source["metadata"], null);
	        this.accepted_at = this.convertValues(source["accepted_at"], null);
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
	        this.issue_key = source["issue_key"];
	        this.project_id = source["project_id"];
	        this.title = source["title"];
	        this.attempt = source["attempt"];
	        this.active = source["active"];
	        this.max_review_rounds = source["max_review_rounds"];
	        this.attempts_left = source["attempts_left"];
	        this.pending_comments = source["pending_comments"];
	        this.assignee = this.convertValues(source["assignee"], AgentRef);
	        this.reviewer = this.convertValues(source["reviewer"], AgentRef);
	        this.repositories = this.convertValues(source["repositories"], RepositoryState);
	        this.runs = this.convertValues(source["runs"], Turn);
	        this.commands = this.convertValues(source["commands"], Command);
	        this.verification = this.convertValues(source["verification"], Verification);
	        this.metrics = this.convertValues(source["metrics"], Metrics);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	
	export class StartRequest {
	    issue_id: number;
	    key: string;
	    fresh: boolean;
	    continue: boolean;
	
	    static createFrom(source: any = {}) {
	        return new StartRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.issue_id = source["issue_id"];
	        this.key = source["key"];
	        this.fresh = source["fresh"];
	        this.continue = source["continue"];
	    }
	}
	

}

export namespace inspect {
	
	export class ChangedFile {
	    path: string;
	    original: string;
	    status: string;
	    staged: boolean;
	    unstaged: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ChangedFile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.original = source["original"];
	        this.status = source["status"];
	        this.staged = source["staged"];
	        this.unstaged = source["unstaged"];
	    }
	}
	export class Status {
	    branch: string;
	    detached: boolean;
	    head: string;
	    upstream: string;
	    ahead: number;
	    behind: number;
	    files: ChangedFile[];
	    hidden: number;
	    truncated: boolean;
	    // Go type: time
	    inspected_at: any;
	
	    static createFrom(source: any = {}) {
	        return new Status(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.branch = source["branch"];
	        this.detached = source["detached"];
	        this.head = source["head"];
	        this.upstream = source["upstream"];
	        this.ahead = source["ahead"];
	        this.behind = source["behind"];
	        this.files = this.convertValues(source["files"], ChangedFile);
	        this.hidden = source["hidden"];
	        this.truncated = source["truncated"];
	        this.inspected_at = this.convertValues(source["inspected_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace knowledge {
	
	export class KnowledgeContextRequest {
	    repositoryDir: string;
	    agentId: string;
	    root: string;
	    role: string;
	    languages: string[];
	    assigned: string[];
	    assignedGroups: string[];
	    task: string;
	    phase?: string;
	    skipRoleDocuments?: boolean;
	    manifestFirst?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new KnowledgeContextRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.repositoryDir = source["repositoryDir"];
	        this.agentId = source["agentId"];
	        this.root = source["root"];
	        this.role = source["role"];
	        this.languages = source["languages"];
	        this.assigned = source["assigned"];
	        this.assignedGroups = source["assignedGroups"];
	        this.task = source["task"];
	        this.phase = source["phase"];
	        this.skipRoleDocuments = source["skipRoleDocuments"];
	        this.manifestFirst = source["manifestFirst"];
	    }
	}
	export class KnowledgeEntry {
	    group?: string;
	    capabilities?: string[];
	    id: string;
	    title?: string;
	    description?: string;
	    path: string;
	    kind: string;
	    load?: string;
	    status?: string;
	    roles?: string[];
	    languages?: string[];
	    sha256?: string;
	    bytes: number;
	    tokens: number;
	
	    static createFrom(source: any = {}) {
	        return new KnowledgeEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.group = source["group"];
	        this.capabilities = source["capabilities"];
	        this.id = source["id"];
	        this.title = source["title"];
	        this.description = source["description"];
	        this.path = source["path"];
	        this.kind = source["kind"];
	        this.load = source["load"];
	        this.status = source["status"];
	        this.roles = source["roles"];
	        this.languages = source["languages"];
	        this.sha256 = source["sha256"];
	        this.bytes = source["bytes"];
	        this.tokens = source["tokens"];
	    }
	}
	export class KnowledgeGroup {
	    id: string;
	    title: string;
	
	    static createFrom(source: any = {}) {
	        return new KnowledgeGroup(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	    }
	}
	export class KnowledgePack {
	    groups?: KnowledgeGroup[];
	    schemaVersion: number;
	    id: string;
	    version: string;
	    status: string;
	    language: string;
	    entries: KnowledgeEntry[];
	    root: string;
	    ref: string;
	    repository?: string;
	    manifest?: string;
	
	    static createFrom(source: any = {}) {
	        return new KnowledgePack(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.groups = this.convertValues(source["groups"], KnowledgeGroup);
	        this.schemaVersion = source["schemaVersion"];
	        this.id = source["id"];
	        this.version = source["version"];
	        this.status = source["status"];
	        this.language = source["language"];
	        this.entries = this.convertValues(source["entries"], KnowledgeEntry);
	        this.root = source["root"];
	        this.ref = source["ref"];
	        this.repository = source["repository"];
	        this.manifest = source["manifest"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class KnowledgeTraceEvent {
	    runId?: string;
	    agentId?: string;
	    at?: string;
	    kind: string;
	    documentId?: string;
	    status?: string;
	    reason?: string;
	    sha256?: string;
	    estimatedTokens?: number;
	    inputTokens?: number;
	    outputTokens?: number;
	    cacheReadTokens?: number;
	    cacheWriteTokens?: number;
	
	    static createFrom(source: any = {}) {
	        return new KnowledgeTraceEvent(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.runId = source["runId"];
	        this.agentId = source["agentId"];
	        this.at = source["at"];
	        this.kind = source["kind"];
	        this.documentId = source["documentId"];
	        this.status = source["status"];
	        this.reason = source["reason"];
	        this.sha256 = source["sha256"];
	        this.estimatedTokens = source["estimatedTokens"];
	        this.inputTokens = source["inputTokens"];
	        this.outputTokens = source["outputTokens"];
	        this.cacheReadTokens = source["cacheReadTokens"];
	        this.cacheWriteTokens = source["cacheWriteTokens"];
	    }
	}

}

export namespace models {
	
	export class AcceptedIssue {
	    issue_id: number;
	    key: string;
	    execution_id?: number;
	    review?: string;
	
	    static createFrom(source: any = {}) {
	        return new AcceptedIssue(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.issue_id = source["issue_id"];
	        this.key = source["key"];
	        this.execution_id = source["execution_id"];
	        this.review = source["review"];
	    }
	}
	export class AgentMetadata {
	    knowledge_root?: string;
	    languages?: string[];
	    assigned?: string[];
	    assigned_groups?: string[];
	
	    static createFrom(source: any = {}) {
	        return new AgentMetadata(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.knowledge_root = source["knowledge_root"];
	        this.languages = source["languages"];
	        this.assigned = source["assigned"];
	        this.assigned_groups = source["assigned_groups"];
	    }
	}
	export class Agent {
	    id: number;
	    username: string;
	    name: string;
	    role_id: number;
	    status: string;
	    harness: string;
	    model: string;
	    effort: string;
	    metadata: AgentMetadata;
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    updated_at: any;
	
	    static createFrom(source: any = {}) {
	        return new Agent(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.username = source["username"];
	        this.name = source["name"];
	        this.role_id = source["role_id"];
	        this.status = source["status"];
	        this.harness = source["harness"];
	        this.model = source["model"];
	        this.effort = source["effort"];
	        this.metadata = this.convertValues(source["metadata"], AgentMetadata);
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class ApprovedDocument {
	    document_id: number;
	    key: string;
	    type: string;
	    title: string;
	    revision: number;
	    content_sha256: string;
	
	    static createFrom(source: any = {}) {
	        return new ApprovedDocument(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.document_id = source["document_id"];
	        this.key = source["key"];
	        this.type = source["type"];
	        this.title = source["title"];
	        this.revision = source["revision"];
	        this.content_sha256 = source["content_sha256"];
	    }
	}
	export class ContextItem {
	    ref: string;
	    status: string;
	    bytes: number;
	    offset?: number;
	    supplied?: number;
	
	    static createFrom(source: any = {}) {
	        return new ContextItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ref = source["ref"];
	        this.status = source["status"];
	        this.bytes = source["bytes"];
	        this.offset = source["offset"];
	        this.supplied = source["supplied"];
	    }
	}
	export class ContextCall {
	    action: string;
	    // Go type: time
	    at: any;
	    duration_us: number;
	    bytes: number;
	    note?: string;
	    items?: ContextItem[];
	
	    static createFrom(source: any = {}) {
	        return new ContextCall(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.action = source["action"];
	        this.at = this.convertValues(source["at"], null);
	        this.duration_us = source["duration_us"];
	        this.bytes = source["bytes"];
	        this.note = source["note"];
	        this.items = this.convertValues(source["items"], ContextItem);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ContextEntry {
	    kind: string;
	    ref: string;
	    section?: number;
	    digest?: string;
	    status?: string;
	    reason: string;
	    required: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ContextEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.ref = source["ref"];
	        this.section = source["section"];
	        this.digest = source["digest"];
	        this.status = source["status"];
	        this.reason = source["reason"];
	        this.required = source["required"];
	    }
	}
	
	export class ContextManifest {
	    version: number;
	    entries: ContextEntry[];
	
	    static createFrom(source: any = {}) {
	        return new ContextManifest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.version = source["version"];
	        this.entries = this.convertValues(source["entries"], ContextEntry);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Repository {
	    id: number;
	    name: string;
	    local_path: string;
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    updated_at: any;
	
	    static createFrom(source: any = {}) {
	        return new Repository(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.local_path = source["local_path"];
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ProjectEnvironment {
	    name: string;
	    access: string;
	    target?: string;
	    tools?: string;
	
	    static createFrom(source: any = {}) {
	        return new ProjectEnvironment(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.access = source["access"];
	        this.target = source["target"];
	        this.tools = source["tools"];
	    }
	}
	export class ProjectTool {
	    enabled: boolean;
	    notes?: string;
	
	    static createFrom(source: any = {}) {
	        return new ProjectTool(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.notes = source["notes"];
	    }
	}
	export class ProjectProfile {
	    application?: string;
	    architecture?: string;
	    languages?: string;
	    frameworks?: string;
	    storage?: string;
	    capabilities?: string;
	    exclude?: string;
	    instructions?: string;
	
	    static createFrom(source: any = {}) {
	        return new ProjectProfile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.application = source["application"];
	        this.architecture = source["architecture"];
	        this.languages = source["languages"];
	        this.frameworks = source["frameworks"];
	        this.storage = source["storage"];
	        this.capabilities = source["capabilities"];
	        this.exclude = source["exclude"];
	        this.instructions = source["instructions"];
	    }
	}
	export class ContextPreview {
	    agent_id: number;
	    agent_name: string;
	    harness: string;
	    role: string;
	    role_instructions: string;
	    global_documents: Record<string, string>;
	    assigned: string[];
	    assigned_groups: string[];
	    knowledge_root: string;
	    knowledge_version: string;
	    knowledge_status: string;
	    knowledge_revision: string;
	    bootstrap_content: string;
	    knowledge_index: string;
	    loaded_documents: string[];
	    available_documents: string[];
	    project_id?: number;
	    project_name?: string;
	    project_profile?: ProjectProfile;
	    project_tools?: Record<string, ProjectTool>;
	    project_environments?: ProjectEnvironment[];
	    project_sources?: Record<string, Array<string>>;
	    project_repositories?: Repository[];
	    project_knowledge?: Record<string, string>;
	    effective_instructions: string;
	    context_digest: string;
	    estimated_tokens: number;
	    built_at: string;
	    issue_specific_note: string;
	
	    static createFrom(source: any = {}) {
	        return new ContextPreview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.agent_id = source["agent_id"];
	        this.agent_name = source["agent_name"];
	        this.harness = source["harness"];
	        this.role = source["role"];
	        this.role_instructions = source["role_instructions"];
	        this.global_documents = source["global_documents"];
	        this.assigned = source["assigned"];
	        this.assigned_groups = source["assigned_groups"];
	        this.knowledge_root = source["knowledge_root"];
	        this.knowledge_version = source["knowledge_version"];
	        this.knowledge_status = source["knowledge_status"];
	        this.knowledge_revision = source["knowledge_revision"];
	        this.bootstrap_content = source["bootstrap_content"];
	        this.knowledge_index = source["knowledge_index"];
	        this.loaded_documents = source["loaded_documents"];
	        this.available_documents = source["available_documents"];
	        this.project_id = source["project_id"];
	        this.project_name = source["project_name"];
	        this.project_profile = this.convertValues(source["project_profile"], ProjectProfile);
	        this.project_tools = this.convertValues(source["project_tools"], ProjectTool, true);
	        this.project_environments = this.convertValues(source["project_environments"], ProjectEnvironment);
	        this.project_sources = source["project_sources"];
	        this.project_repositories = this.convertValues(source["project_repositories"], Repository);
	        this.project_knowledge = source["project_knowledge"];
	        this.effective_instructions = source["effective_instructions"];
	        this.context_digest = source["context_digest"];
	        this.estimated_tokens = source["estimated_tokens"];
	        this.built_at = source["built_at"];
	        this.issue_specific_note = source["issue_specific_note"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DesktopSettings {
	    budget_cents: number;
	    currency: string;
	    budget_enforcement: string;
	    native_profile: string;
	    knowledge_loading: string;
	    claude_isolation?: string;
	    claude_isolation_levers?: string[];
	    require_skill_exclusions?: boolean;
	    inline_chat_knowledge?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new DesktopSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.budget_cents = source["budget_cents"];
	        this.currency = source["currency"];
	        this.budget_enforcement = source["budget_enforcement"];
	        this.native_profile = source["native_profile"];
	        this.knowledge_loading = source["knowledge_loading"];
	        this.claude_isolation = source["claude_isolation"];
	        this.claude_isolation_levers = source["claude_isolation_levers"];
	        this.require_skill_exclusions = source["require_skill_exclusions"];
	        this.inline_chat_knowledge = source["inline_chat_knowledge"];
	    }
	}
	export class ExecutionFile {
	    path: string;
	    status: string;
	    added: number;
	    deleted: number;
	
	    static createFrom(source: any = {}) {
	        return new ExecutionFile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.status = source["status"];
	        this.added = source["added"];
	        this.deleted = source["deleted"];
	    }
	}
	export class ParticipantContext {
	    knowledge_version?: string;
	    knowledge_index?: string;
	    loaded_documents?: string[];
	    available_documents?: string[];
	    role_bytes: number;
	    knowledge_bytes: number;
	    // Go type: time
	    built_at: any;
	
	    static createFrom(source: any = {}) {
	        return new ParticipantContext(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.knowledge_version = source["knowledge_version"];
	        this.knowledge_index = source["knowledge_index"];
	        this.loaded_documents = source["loaded_documents"];
	        this.available_documents = source["available_documents"];
	        this.role_bytes = source["role_bytes"];
	        this.knowledge_bytes = source["knowledge_bytes"];
	        this.built_at = this.convertValues(source["built_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ParticipantMetadata {
	    agent_name?: string;
	    role?: string;
	    model?: string;
	    context_text?: string;
	    context: ParticipantContext;
	
	    static createFrom(source: any = {}) {
	        return new ParticipantMetadata(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.agent_name = source["agent_name"];
	        this.role = source["role"];
	        this.model = source["model"];
	        this.context_text = source["context_text"];
	        this.context = this.convertValues(source["context"], ParticipantContext);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ExecutionParticipant {
	    id: number;
	    execution_id: number;
	    agent_id: number;
	    username: string;
	    harness: string;
	    duty: string;
	    workdir: string;
	    read_message_id: number;
	    metadata: ParticipantMetadata;
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    updated_at: any;
	
	    static createFrom(source: any = {}) {
	        return new ExecutionParticipant(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.execution_id = source["execution_id"];
	        this.agent_id = source["agent_id"];
	        this.username = source["username"];
	        this.harness = source["harness"];
	        this.duty = source["duty"];
	        this.workdir = source["workdir"];
	        this.read_message_id = source["read_message_id"];
	        this.metadata = this.convertValues(source["metadata"], ParticipantMetadata);
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class RepositoryIntegration {
	    snapshot_commit: string;
	    branch: string;
	    commit: string;
	    // Go type: time
	    checked_at: any;
	
	    static createFrom(source: any = {}) {
	        return new RepositoryIntegration(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.snapshot_commit = source["snapshot_commit"];
	        this.branch = source["branch"];
	        this.commit = source["commit"];
	        this.checked_at = this.convertValues(source["checked_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ExecutionRepository {
	    repository_id: number;
	    base: string;
	    dir: string;
	    git_dir: string;
	    branch: string;
	    start_branch?: string;
	    snapshot_commit?: string;
	    patch_path?: string;
	    patch_checksum?: string;
	    patch_truncated?: boolean;
	    files?: ExecutionFile[];
	    integration?: RepositoryIntegration;
	
	    static createFrom(source: any = {}) {
	        return new ExecutionRepository(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.repository_id = source["repository_id"];
	        this.base = source["base"];
	        this.dir = source["dir"];
	        this.git_dir = source["git_dir"];
	        this.branch = source["branch"];
	        this.start_branch = source["start_branch"];
	        this.snapshot_commit = source["snapshot_commit"];
	        this.patch_path = source["patch_path"];
	        this.patch_checksum = source["patch_checksum"];
	        this.patch_truncated = source["patch_truncated"];
	        this.files = this.convertValues(source["files"], ExecutionFile);
	        this.integration = this.convertValues(source["integration"], RepositoryIntegration);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class IssueScope {
	    repository_ids?: number[];
	    base_branch?: string;
	    context?: ContextManifest;
	
	    static createFrom(source: any = {}) {
	        return new IssueScope(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.repository_ids = source["repository_ids"];
	        this.base_branch = source["base_branch"];
	        this.context = this.convertValues(source["context"], ContextManifest);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Issue {
	    id: number;
	    key: string;
	    project_id: number;
	    assignee_id?: number;
	    reviewer_id?: number;
	    title: string;
	    description: string;
	    priority: string;
	    status: string;
	    workspace_policy: string;
	    commit_policy: string;
	    scope: IssueScope;
	    objective_id?: number;
	    approval_id?: number;
	    depends_on: number[];
	    version: number;
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    updated_at: any;
	
	    static createFrom(source: any = {}) {
	        return new Issue(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.key = source["key"];
	        this.project_id = source["project_id"];
	        this.assignee_id = source["assignee_id"];
	        this.reviewer_id = source["reviewer_id"];
	        this.title = source["title"];
	        this.description = source["description"];
	        this.priority = source["priority"];
	        this.status = source["status"];
	        this.workspace_policy = source["workspace_policy"];
	        this.commit_policy = source["commit_policy"];
	        this.scope = this.convertValues(source["scope"], IssueScope);
	        this.objective_id = source["objective_id"];
	        this.approval_id = source["approval_id"];
	        this.depends_on = source["depends_on"];
	        this.version = source["version"];
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class IssueActivityMetadata {
	    from?: string;
	    to?: string;
	    override?: boolean;
	    reason?: string;
	
	    static createFrom(source: any = {}) {
	        return new IssueActivityMetadata(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.from = source["from"];
	        this.to = source["to"];
	        this.override = source["override"];
	        this.reason = source["reason"];
	    }
	}
	export class IssueActivity {
	    id: number;
	    issue_id: number;
	    kind: string;
	    actor: string;
	    metadata: IssueActivityMetadata;
	    // Go type: time
	    created_at: any;
	
	    static createFrom(source: any = {}) {
	        return new IssueActivity(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.issue_id = source["issue_id"];
	        this.kind = source["kind"];
	        this.actor = source["actor"];
	        this.metadata = this.convertValues(source["metadata"], IssueActivityMetadata);
	        this.created_at = this.convertValues(source["created_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class IssueComment {
	    id: number;
	    issue_id: number;
	    key?: string;
	    actor: string;
	    content: string;
	    // Go type: time
	    created_at: any;
	
	    static createFrom(source: any = {}) {
	        return new IssueComment(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.issue_id = source["issue_id"];
	        this.key = source["key"];
	        this.actor = source["actor"];
	        this.content = source["content"];
	        this.created_at = this.convertValues(source["created_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class Knowledge {
	    id: number;
	    name: string;
	    status: string;
	    content: string;
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    updated_at: any;
	
	    static createFrom(source: any = {}) {
	        return new Knowledge(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.status = source["status"];
	        this.content = source["content"];
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class KnowledgeSource {
	    root: string;
	    repository?: string;
	    ref?: string;
	    manifest?: string;
	
	    static createFrom(source: any = {}) {
	        return new KnowledgeSource(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.root = source["root"];
	        this.repository = source["repository"];
	        this.ref = source["ref"];
	        this.manifest = source["manifest"];
	    }
	}
	export class SessionCommand {
	    name: string;
	    description?: string;
	    hint?: string;
	
	    static createFrom(source: any = {}) {
	        return new SessionCommand(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.description = source["description"];
	        this.hint = source["hint"];
	    }
	}
	export class LatestSession {
	    session_id: string;
	    scope?: string;
	    context_size?: number;
	    context_used?: number;
	    commands?: SessionCommand[];
	
	    static createFrom(source: any = {}) {
	        return new LatestSession(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.session_id = source["session_id"];
	        this.scope = source["scope"];
	        this.context_size = source["context_size"];
	        this.context_used = source["context_used"];
	        this.commands = this.convertValues(source["commands"], SessionCommand);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class LaunchPreview {
	    profile: string;
	    fingerprint?: string;
	    native: agent.NativeLaunch;
	    unenforced?: string[];
	    refusal?: string;
	
	    static createFrom(source: any = {}) {
	        return new LaunchPreview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.profile = source["profile"];
	        this.fingerprint = source["fingerprint"];
	        this.native = this.convertValues(source["native"], agent.NativeLaunch);
	        this.unenforced = source["unenforced"];
	        this.refusal = source["refusal"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MessageFollowUp {
	    objective?: string;
	    automatic?: boolean;
	    carries?: string[];
	
	    static createFrom(source: any = {}) {
	        return new MessageFollowUp(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.objective = source["objective"];
	        this.automatic = source["automatic"];
	        this.carries = source["carries"];
	    }
	}
	export class MessageObjectiveEvent {
	    key: string;
	    issue?: string;
	    kind: string;
	
	    static createFrom(source: any = {}) {
	        return new MessageObjectiveEvent(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.issue = source["issue"];
	        this.kind = source["kind"];
	    }
	}
	export class MessageAttachment {
	    name: string;
	    mime_type?: string;
	    size: number;
	    path?: string;
	
	    static createFrom(source: any = {}) {
	        return new MessageAttachment(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.mime_type = source["mime_type"];
	        this.size = source["size"];
	        this.path = source["path"];
	    }
	}
	export class TurnContext {
	    calls?: ContextCall[];
	    omitted?: number;
	    bytes: number;
	    budget: number;
	
	    static createFrom(source: any = {}) {
	        return new TurnContext(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.calls = this.convertValues(source["calls"], ContextCall);
	        this.omitted = source["omitted"];
	        this.bytes = source["bytes"];
	        this.budget = source["budget"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MessageRun {
	    harness: string;
	    session_id?: string;
	    session_reused?: boolean;
	    session_resumed?: boolean;
	    stopped?: boolean;
	    context_used?: number;
	    context_size?: number;
	    peak_context?: number;
	    memory?: TurnContext;
	
	    static createFrom(source: any = {}) {
	        return new MessageRun(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.harness = source["harness"];
	        this.session_id = source["session_id"];
	        this.session_reused = source["session_reused"];
	        this.session_resumed = source["session_resumed"];
	        this.stopped = source["stopped"];
	        this.context_used = source["context_used"];
	        this.context_size = source["context_size"];
	        this.peak_context = source["peak_context"];
	        this.memory = this.convertValues(source["memory"], TurnContext);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MessageBlock {
	    kind: string;
	    text?: string;
	    id: string;
	    label?: string;
	    status?: string;
	    output?: string;
	
	    static createFrom(source: any = {}) {
	        return new MessageBlock(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.text = source["text"];
	        this.id = source["id"];
	        this.label = source["label"];
	        this.status = source["status"];
	        this.output = source["output"];
	    }
	}
	export class MessageDelivery {
	    recipient: string;
	    status: string;
	    turn_id?: number;
	    error?: string;
	    forwarded_to?: string;
	
	    static createFrom(source: any = {}) {
	        return new MessageDelivery(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.recipient = source["recipient"];
	        this.status = source["status"];
	        this.turn_id = source["turn_id"];
	        this.error = source["error"];
	        this.forwarded_to = source["forwarded_to"];
	    }
	}
	export class MessageReview {
	    summary: string;
	    verification: string;
	
	    static createFrom(source: any = {}) {
	        return new MessageReview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.summary = source["summary"];
	        this.verification = source["verification"];
	    }
	}
	export class MessageMetadata {
	    review?: MessageReview;
	    deliveries?: MessageDelivery[];
	    blocks?: MessageBlock[];
	    error?: string;
	    run?: MessageRun;
	    attachments?: MessageAttachment[];
	    steered?: boolean;
	    lead?: boolean;
	    plan_event?: MessageObjectiveEvent;
	    follow_up?: MessageFollowUp;
	
	    static createFrom(source: any = {}) {
	        return new MessageMetadata(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.review = this.convertValues(source["review"], MessageReview);
	        this.deliveries = this.convertValues(source["deliveries"], MessageDelivery);
	        this.blocks = this.convertValues(source["blocks"], MessageBlock);
	        this.error = source["error"];
	        this.run = this.convertValues(source["run"], MessageRun);
	        this.attachments = this.convertValues(source["attachments"], MessageAttachment);
	        this.steered = source["steered"];
	        this.lead = source["lead"];
	        this.plan_event = this.convertValues(source["plan_event"], MessageObjectiveEvent);
	        this.follow_up = this.convertValues(source["follow_up"], MessageFollowUp);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Message {
	    id: number;
	    conversation_id: number;
	    execution_id?: number;
	    attempt_id?: number;
	    turn_id?: number;
	    key?: string;
	    checksum?: string;
	    type: string;
	    verdict?: string;
	    sender_type: string;
	    sender: string;
	    recipient?: string;
	    content: string;
	    metadata: MessageMetadata;
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    updated_at: any;
	
	    static createFrom(source: any = {}) {
	        return new Message(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.conversation_id = source["conversation_id"];
	        this.execution_id = source["execution_id"];
	        this.attempt_id = source["attempt_id"];
	        this.turn_id = source["turn_id"];
	        this.key = source["key"];
	        this.checksum = source["checksum"];
	        this.type = source["type"];
	        this.verdict = source["verdict"];
	        this.sender_type = source["sender_type"];
	        this.sender = source["sender"];
	        this.recipient = source["recipient"];
	        this.content = source["content"];
	        this.metadata = this.convertValues(source["metadata"], MessageMetadata);
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	
	
	
	
	
	
	export class ObjectiveImport {
	    plan_id: number;
	    plan_key: string;
	    plan_uid: string;
	    orchestration: string;
	    follow_ups: string;
	    conversation_id?: number;
	    shares_conversation_with: string[];
	    excluded_issues: string[];
	
	    static createFrom(source: any = {}) {
	        return new ObjectiveImport(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.plan_id = source["plan_id"];
	        this.plan_key = source["plan_key"];
	        this.plan_uid = source["plan_uid"];
	        this.orchestration = source["orchestration"];
	        this.follow_ups = source["follow_ups"];
	        this.conversation_id = source["conversation_id"];
	        this.shares_conversation_with = source["shares_conversation_with"];
	        this.excluded_issues = source["excluded_issues"];
	    }
	}
	export class ObjectiveMember {
	    document_id?: number;
	    issue_id?: number;
	    key: string;
	
	    static createFrom(source: any = {}) {
	        return new ObjectiveMember(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.document_id = source["document_id"];
	        this.issue_id = source["issue_id"];
	        this.key = source["key"];
	    }
	}
	export class ObjectiveEventMetadata {
	    reason?: string;
	    conversation_id?: number;
	    primary_conversation_id?: number;
	    title?: string;
	    description?: string;
	    scope?: string;
	    documents?: ApprovedDocument[];
	    orchestration?: string;
	    follow_ups?: string;
	    member?: ObjectiveMember;
	    report?: ApprovedDocument;
	    issues?: AcceptedIssue[];
	    import?: ObjectiveImport;
	
	    static createFrom(source: any = {}) {
	        return new ObjectiveEventMetadata(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.reason = source["reason"];
	        this.conversation_id = source["conversation_id"];
	        this.primary_conversation_id = source["primary_conversation_id"];
	        this.title = source["title"];
	        this.description = source["description"];
	        this.scope = source["scope"];
	        this.documents = this.convertValues(source["documents"], ApprovedDocument);
	        this.orchestration = source["orchestration"];
	        this.follow_ups = source["follow_ups"];
	        this.member = this.convertValues(source["member"], ObjectiveMember);
	        this.report = this.convertValues(source["report"], ApprovedDocument);
	        this.issues = this.convertValues(source["issues"], AcceptedIssue);
	        this.import = this.convertValues(source["import"], ObjectiveImport);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ObjectiveEvent {
	    id: number;
	    objective_id: number;
	    kind: string;
	    actor: string;
	    author: string;
	    metadata: ObjectiveEventMetadata;
	    // Go type: time
	    created_at: any;
	
	    static createFrom(source: any = {}) {
	        return new ObjectiveEvent(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.objective_id = source["objective_id"];
	        this.kind = source["kind"];
	        this.actor = source["actor"];
	        this.author = source["author"];
	        this.metadata = this.convertValues(source["metadata"], ObjectiveEventMetadata);
	        this.created_at = this.convertValues(source["created_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	
	
	
	
	
	
	export class ReportCommit {
	    repository_id: number;
	    repository: string;
	    sha: string;
	
	    static createFrom(source: any = {}) {
	        return new ReportCommit(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.repository_id = source["repository_id"];
	        this.repository = source["repository"];
	        this.sha = source["sha"];
	    }
	}
	export class ReportSubject {
	    verdict?: string;
	    commits?: ReportCommit[];
	
	    static createFrom(source: any = {}) {
	        return new ReportSubject(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.verdict = source["verdict"];
	        this.commits = this.convertValues(source["commits"], ReportCommit);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	export class RoleImport {
	    source_id: string;
	    stable_id: string;
	    version?: string;
	    revision?: string;
	    checksum: string;
	
	    static createFrom(source: any = {}) {
	        return new RoleImport(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.source_id = source["source_id"];
	        this.stable_id = source["stable_id"];
	        this.version = source["version"];
	        this.revision = source["revision"];
	        this.checksum = source["checksum"];
	    }
	}
	export class RoleMetadata {
	    import?: RoleImport;
	    skill_exclusions?: Record<string, Array<string>>;
	
	    static createFrom(source: any = {}) {
	        return new RoleMetadata(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.import = this.convertValues(source["import"], RoleImport);
	        this.skill_exclusions = source["skill_exclusions"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Role {
	    id: number;
	    name: string;
	    instructions: string;
	    status: string;
	    metadata: RoleMetadata;
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    updated_at: any;
	
	    static createFrom(source: any = {}) {
	        return new Role(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.instructions = source["instructions"];
	        this.status = source["status"];
	        this.metadata = this.convertValues(source["metadata"], RoleMetadata);
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	
	export class SettingsMetadata {
	    desktop: DesktopSettings;
	    harness_paths?: Record<string, string>;
	    knowledge_source?: KnowledgeSource;
	
	    static createFrom(source: any = {}) {
	        return new SettingsMetadata(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.desktop = this.convertValues(source["desktop"], DesktopSettings);
	        this.harness_paths = source["harness_paths"];
	        this.knowledge_source = this.convertValues(source["knowledge_source"], KnowledgeSource);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Settings {
	    id: number;
	    project_id?: number;
	    metadata: SettingsMetadata;
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    updated_at: any;
	
	    static createFrom(source: any = {}) {
	        return new Settings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.project_id = source["project_id"];
	        this.metadata = this.convertValues(source["metadata"], SettingsMetadata);
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	export class UsageCounters {
	    uncached_input?: number;
	    cache_read?: number;
	    cache_write?: number;
	    output?: number;
	    reasoning?: number;
	    cost_micro_usd?: number;
	
	    static createFrom(source: any = {}) {
	        return new UsageCounters(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.uncached_input = source["uncached_input"];
	        this.cache_read = source["cache_read"];
	        this.cache_write = source["cache_write"];
	        this.output = source["output"];
	        this.reasoning = source["reasoning"];
	        this.cost_micro_usd = source["cost_micro_usd"];
	    }
	}
	export class UsageMetadata {
	    cumulative?: UsageCounters;
	    session_id?: string;
	    context_window?: number;
	
	    static createFrom(source: any = {}) {
	        return new UsageMetadata(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.cumulative = this.convertValues(source["cumulative"], UsageCounters);
	        this.session_id = source["session_id"];
	        this.context_window = source["context_window"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Usage {
	    id: number;
	    turn_id?: number;
	    message_id?: number;
	    harness: string;
	    model: string;
	    uncached_input?: number;
	    cache_read?: number;
	    cache_write?: number;
	    output?: number;
	    reasoning?: number;
	    peak_context?: number;
	    cost_micro_usd?: number;
	    cost_kind: string;
	    coverage: string;
	    normalization_version: number;
	    metadata: UsageMetadata;
	    // Go type: time
	    created_at: any;
	
	    static createFrom(source: any = {}) {
	        return new Usage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.turn_id = source["turn_id"];
	        this.message_id = source["message_id"];
	        this.harness = source["harness"];
	        this.model = source["model"];
	        this.uncached_input = source["uncached_input"];
	        this.cache_read = source["cache_read"];
	        this.cache_write = source["cache_write"];
	        this.output = source["output"];
	        this.reasoning = source["reasoning"];
	        this.peak_context = source["peak_context"];
	        this.cost_micro_usd = source["cost_micro_usd"];
	        this.cost_kind = source["cost_kind"];
	        this.coverage = source["coverage"];
	        this.normalization_version = source["normalization_version"];
	        this.metadata = this.convertValues(source["metadata"], UsageMetadata);
	        this.created_at = this.convertValues(source["created_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	

}

export namespace objective {
	
	export class ShownIssue {
	    issue_id: number;
	    execution_id: number;
	    review: string;
	
	    static createFrom(source: any = {}) {
	        return new ShownIssue(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.issue_id = source["issue_id"];
	        this.execution_id = source["execution_id"];
	        this.review = source["review"];
	    }
	}
	export class DocumentRevision {
	    document_id: number;
	    revision: number;
	
	    static createFrom(source: any = {}) {
	        return new DocumentRevision(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.document_id = source["document_id"];
	        this.revision = source["revision"];
	    }
	}
	export class Accept {
	    objective_id: number;
	    report: DocumentRevision;
	    issues: ShownIssue[];
	    note: string;
	
	    static createFrom(source: any = {}) {
	        return new Accept(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.objective_id = source["objective_id"];
	        this.report = this.convertValues(source["report"], DocumentRevision);
	        this.issues = this.convertValues(source["issues"], ShownIssue);
	        this.note = source["note"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Approve {
	    objective_id: number;
	    version: number;
	    documents: DocumentRevision[];
	
	    static createFrom(source: any = {}) {
	        return new Approve(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.objective_id = source["objective_id"];
	        this.version = source["version"];
	        this.documents = this.convertValues(source["documents"], DocumentRevision);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Lead {
	    id: number;
	    name: string;
	    harness: string;
	
	    static createFrom(source: any = {}) {
	        return new Lead(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.harness = source["harness"];
	    }
	}
	export class ConversationOptions {
	    leads: Lead[];
	    conversations: document.Conversation[];
	
	    static createFrom(source: any = {}) {
	        return new ConversationOptions(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.leads = this.convertValues(source["leads"], Lead);
	        this.conversations = this.convertValues(source["conversations"], document.Conversation);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Document {
	    id: number;
	    key: string;
	    type: string;
	    title: string;
	    revision: number;
	    approved_revision: number;
	    content_sha256: string;
	    material: boolean;
	    verdict?: string;
	    supersedes?: string;
	    author: string;
	    // Go type: time
	    updated_at: any;
	
	    static createFrom(source: any = {}) {
	        return new Document(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.key = source["key"];
	        this.type = source["type"];
	        this.title = source["title"];
	        this.revision = source["revision"];
	        this.approved_revision = source["approved_revision"];
	        this.content_sha256 = source["content_sha256"];
	        this.material = source["material"];
	        this.verdict = source["verdict"];
	        this.supersedes = source["supersedes"];
	        this.author = source["author"];
	        this.updated_at = this.convertValues(source["updated_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class Note {
	    key: string;
	    issue?: string;
	    kind: string;
	    text: string;
	    // Go type: time
	    at: any;
	
	    static createFrom(source: any = {}) {
	        return new Note(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.issue = source["issue"];
	        this.kind = source["kind"];
	        this.text = source["text"];
	        this.at = this.convertValues(source["at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class FollowUp {
	    objective_id: number;
	    objective: string;
	    conversation: document.Conversation;
	    state: string;
	    orchestration: string;
	    project_id: number;
	    conversation_id: number;
	    agent_id: number;
	    notes: Note[];
	    today: number;
	    cap: number;
	    due: boolean;
	
	    static createFrom(source: any = {}) {
	        return new FollowUp(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.objective_id = source["objective_id"];
	        this.objective = source["objective"];
	        this.conversation = this.convertValues(source["conversation"], document.Conversation);
	        this.state = source["state"];
	        this.orchestration = source["orchestration"];
	        this.project_id = source["project_id"];
	        this.conversation_id = source["conversation_id"];
	        this.agent_id = source["agent_id"];
	        this.notes = this.convertValues(source["notes"], Note);
	        this.today = source["today"];
	        this.cap = source["cap"];
	        this.due = source["due"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Issue {
	    id: number;
	    key: string;
	    title: string;
	    status: string;
	    objective_id?: number;
	    assignee_id?: number;
	    reviewer_id?: number;
	    planned: boolean;
	    depends_on: string[];
	    waiting: string[];
	    execution_id?: number;
	    phase?: string;
	    cause?: string;
	    verdict?: string;
	    review?: string;
	    reviewed: boolean;
	    integrated: boolean;
	    commits?: string[];
	
	    static createFrom(source: any = {}) {
	        return new Issue(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.key = source["key"];
	        this.title = source["title"];
	        this.status = source["status"];
	        this.objective_id = source["objective_id"];
	        this.assignee_id = source["assignee_id"];
	        this.reviewer_id = source["reviewer_id"];
	        this.planned = source["planned"];
	        this.depends_on = source["depends_on"];
	        this.waiting = source["waiting"];
	        this.execution_id = source["execution_id"];
	        this.phase = source["phase"];
	        this.cause = source["cause"];
	        this.verdict = source["verdict"];
	        this.review = source["review"];
	        this.reviewed = source["reviewed"];
	        this.integrated = source["integrated"];
	        this.commits = source["commits"];
	    }
	}
	
	
	export class Progress {
	    total: number;
	    done: number;
	    reviewed: number;
	    integrated: number;
	    active: number;
	
	    static createFrom(source: any = {}) {
	        return new Progress(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.total = source["total"];
	        this.done = source["done"];
	        this.reviewed = source["reviewed"];
	        this.integrated = source["integrated"];
	        this.active = source["active"];
	    }
	}
	export class Objective {
	    id: number;
	    uid: string;
	    key: string;
	    project_id: number;
	    title: string;
	    description: string;
	    scope: string;
	    orchestration: string;
	    follow_ups: string;
	    conversation_id?: number;
	    author: string;
	    version: number;
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    updated_at: any;
	    project_key: string;
	    stage: string;
	    progress: Progress;
	    approval_id: number;
	    // Go type: time
	    approved_at?: any;
	    // Go type: time
	    accepted_at?: any;
	    change_pending: boolean;
	    ready: boolean;
	    plan: string;
	    conversation: document.Conversation;
	    shared_with: string[];
	    documents: Document[];
	    issues: Issue[];
	    events: models.ObjectiveEvent[];
	    approval?: models.ObjectiveEvent;
	    acceptance?: models.ObjectiveEvent;
	    blockers: string[];
	
	    static createFrom(source: any = {}) {
	        return new Objective(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.uid = source["uid"];
	        this.key = source["key"];
	        this.project_id = source["project_id"];
	        this.title = source["title"];
	        this.description = source["description"];
	        this.scope = source["scope"];
	        this.orchestration = source["orchestration"];
	        this.follow_ups = source["follow_ups"];
	        this.conversation_id = source["conversation_id"];
	        this.author = source["author"];
	        this.version = source["version"];
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
	        this.project_key = source["project_key"];
	        this.stage = source["stage"];
	        this.progress = this.convertValues(source["progress"], Progress);
	        this.approval_id = source["approval_id"];
	        this.approved_at = this.convertValues(source["approved_at"], null);
	        this.accepted_at = this.convertValues(source["accepted_at"], null);
	        this.change_pending = source["change_pending"];
	        this.ready = source["ready"];
	        this.plan = source["plan"];
	        this.conversation = this.convertValues(source["conversation"], document.Conversation);
	        this.shared_with = source["shared_with"];
	        this.documents = this.convertValues(source["documents"], Document);
	        this.issues = this.convertValues(source["issues"], Issue);
	        this.events = this.convertValues(source["events"], models.ObjectiveEvent);
	        this.approval = this.convertValues(source["approval"], models.ObjectiveEvent);
	        this.acceptance = this.convertValues(source["acceptance"], models.ObjectiveEvent);
	        this.blockers = source["blockers"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	export class Summary {
	    id: number;
	    uid: string;
	    key: string;
	    project_id: number;
	    title: string;
	    description: string;
	    scope: string;
	    orchestration: string;
	    follow_ups: string;
	    conversation_id?: number;
	    author: string;
	    version: number;
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    updated_at: any;
	    project_key: string;
	    stage: string;
	    progress: Progress;
	    approval_id: number;
	    // Go type: time
	    approved_at?: any;
	    // Go type: time
	    accepted_at?: any;
	    change_pending: boolean;
	    ready: boolean;
	    plan: string;
	
	    static createFrom(source: any = {}) {
	        return new Summary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.uid = source["uid"];
	        this.key = source["key"];
	        this.project_id = source["project_id"];
	        this.title = source["title"];
	        this.description = source["description"];
	        this.scope = source["scope"];
	        this.orchestration = source["orchestration"];
	        this.follow_ups = source["follow_ups"];
	        this.conversation_id = source["conversation_id"];
	        this.author = source["author"];
	        this.version = source["version"];
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
	        this.project_key = source["project_key"];
	        this.stage = source["stage"];
	        this.progress = this.convertValues(source["progress"], Progress);
	        this.approval_id = source["approval_id"];
	        this.approved_at = this.convertValues(source["approved_at"], null);
	        this.accepted_at = this.convertValues(source["accepted_at"], null);
	        this.change_pending = source["change_pending"];
	        this.ready = source["ready"];
	        this.plan = source["plan"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace project {
	
	export class Project {
	    id: number;
	    name: string;
	    description: string;
	    key: string;
	    delivery_policy: string;
	    // Go type: models
	    metadata: any;
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    updated_at: any;
	    repositories: models.Repository[];
	
	    static createFrom(source: any = {}) {
	        return new Project(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.description = source["description"];
	        this.key = source["key"];
	        this.delivery_policy = source["delivery_policy"];
	        this.metadata = this.convertValues(source["metadata"], null);
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
	        this.repositories = this.convertValues(source["repositories"], models.Repository);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace team {
	
	export class Activity {
	    agent_id: number;
	    runs: number;
	    // Go type: time
	    last_active: any;
	
	    static createFrom(source: any = {}) {
	        return new Activity(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.agent_id = source["agent_id"];
	        this.runs = source["runs"];
	        this.last_active = this.convertValues(source["last_active"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Agent {
	    id: number;
	    username: string;
	    name: string;
	    role_id: number;
	    status: string;
	    harness: string;
	    model: string;
	    effort: string;
	    metadata: models.AgentMetadata;
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    updated_at: any;
	    role: models.Role;
	
	    static createFrom(source: any = {}) {
	        return new Agent(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.username = source["username"];
	        this.name = source["name"];
	        this.role_id = source["role_id"];
	        this.status = source["status"];
	        this.harness = source["harness"];
	        this.model = source["model"];
	        this.effort = source["effort"];
	        this.metadata = this.convertValues(source["metadata"], models.AgentMetadata);
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
	        this.role = this.convertValues(source["role"], models.Role);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Check {
	    name: string;
	    state: string;
	    detail: string;
	    action: string;
	
	    static createFrom(source: any = {}) {
	        return new Check(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.state = source["state"];
	        this.detail = source["detail"];
	        this.action = source["action"];
	    }
	}
	export class Skill {
	    name: string;
	    source: string;
	    scope: string;
	    path: string;
	
	    static createFrom(source: any = {}) {
	        return new Skill(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.source = source["source"];
	        this.scope = source["scope"];
	        this.path = source["path"];
	    }
	}
	export class Inventory {
	    skills: Skill[];
	    warnings: string[];
	
	    static createFrom(source: any = {}) {
	        return new Inventory(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.skills = this.convertValues(source["skills"], Skill);
	        this.warnings = source["warnings"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MCPServer {
	    name: string;
	    source: string;
	    scope: string;
	    enabled: string;
	    connection: string;
	    origin: string;
	
	    static createFrom(source: any = {}) {
	        return new MCPServer(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.source = source["source"];
	        this.scope = source["scope"];
	        this.enabled = source["enabled"];
	        this.connection = source["connection"];
	        this.origin = source["origin"];
	    }
	}
	export class MCPInventory {
	    servers: MCPServer[];
	    warnings: string[];
	
	    static createFrom(source: any = {}) {
	        return new MCPInventory(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.servers = this.convertValues(source["servers"], MCPServer);
	        this.warnings = source["warnings"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class Plugin {
	    name: string;
	    scope: string;
	    version?: string;
	    enabled: string;
	    origin: string;
	
	    static createFrom(source: any = {}) {
	        return new Plugin(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.scope = source["scope"];
	        this.version = source["version"];
	        this.enabled = source["enabled"];
	        this.origin = source["origin"];
	    }
	}
	export class PluginInventory {
	    plugins: Plugin[];
	    warnings: string[];
	
	    static createFrom(source: any = {}) {
	        return new PluginInventory(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.plugins = this.convertValues(source["plugins"], Plugin);
	        this.warnings = source["warnings"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class RoleSyncResult {
	    added: number;
	    updated: number;
	    unchanged: number;
	    removed: number;
	    deactivated: number;
	    conflicts: string[];
	
	    static createFrom(source: any = {}) {
	        return new RoleSyncResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.added = source["added"];
	        this.updated = source["updated"];
	        this.unchanged = source["unchanged"];
	        this.removed = source["removed"];
	        this.deactivated = source["deactivated"];
	        this.conflicts = source["conflicts"];
	    }
	}

}

export namespace terminal {
	
	export class Output {
	    data: string;
	    truncated: boolean;
	    ended: boolean;
	    exit_code: number;
	
	    static createFrom(source: any = {}) {
	        return new Output(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.data = source["data"];
	        this.truncated = source["truncated"];
	        this.ended = source["ended"];
	        this.exit_code = source["exit_code"];
	    }
	}

}

export namespace tracer {
	
	export class Completeness {
	    status: string;
	    reasons: string[];
	
	    static createFrom(source: any = {}) {
	        return new Completeness(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.status = source["status"];
	        this.reasons = source["reasons"];
	    }
	}
	export class Budget {
	    currency: string;
	    limitMicroUsd?: number;
	    coverage: string;
	    enforcement: string;
	
	    static createFrom(source: any = {}) {
	        return new Budget(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.currency = source["currency"];
	        this.limitMicroUsd = source["limitMicroUsd"];
	        this.coverage = source["coverage"];
	        this.enforcement = source["enforcement"];
	    }
	}
	export class Configuration {
	    id: string;
	    fingerprint: string;
	    metadata: Record<string, string>;
	
	    static createFrom(source: any = {}) {
	        return new Configuration(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.fingerprint = source["fingerprint"];
	        this.metadata = source["metadata"];
	    }
	}
	export class ContextItem {
	    id: string;
	    spanId: string;
	    key: string;
	    kind: string;
	    action: string;
	    loadPolicy: string;
	    bytes?: number;
	    estimatedTokens?: number;
	    reason: string;
	    source: string;
	
	    static createFrom(source: any = {}) {
	        return new ContextItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.spanId = source["spanId"];
	        this.key = source["key"];
	        this.kind = source["kind"];
	        this.action = source["action"];
	        this.loadPolicy = source["loadPolicy"];
	        this.bytes = source["bytes"];
	        this.estimatedTokens = source["estimatedTokens"];
	        this.reason = source["reason"];
	        this.source = source["source"];
	    }
	}
	export class Usage {
	    spanId: string;
	    harness: string;
	    model: string;
	    uncachedInputTokens?: number;
	    cacheReadTokens?: number;
	    cacheCreationTokens?: number;
	    outputTokens?: number;
	    reasoningTokens?: number;
	    costMicroUsd?: number;
	    costKind: string;
	    simulated: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Usage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.spanId = source["spanId"];
	        this.harness = source["harness"];
	        this.model = source["model"];
	        this.uncachedInputTokens = source["uncachedInputTokens"];
	        this.cacheReadTokens = source["cacheReadTokens"];
	        this.cacheCreationTokens = source["cacheCreationTokens"];
	        this.outputTokens = source["outputTokens"];
	        this.reasoningTokens = source["reasoningTokens"];
	        this.costMicroUsd = source["costMicroUsd"];
	        this.costKind = source["costKind"];
	        this.simulated = source["simulated"];
	    }
	}
	export class Event {
	    id: string;
	    spanId: string;
	    name: string;
	    atMs: number;
	    source: string;
	    attributes: Record<string, string>;
	
	    static createFrom(source: any = {}) {
	        return new Event(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.spanId = source["spanId"];
	        this.name = source["name"];
	        this.atMs = source["atMs"];
	        this.source = source["source"];
	        this.attributes = source["attributes"];
	    }
	}
	export class Span {
	    id: string;
	    parentId: string;
	    name: string;
	    kind: string;
	    status: string;
	    source: string;
	    startMs: number;
	    durationMs?: number;
	    attributes: Record<string, string>;
	
	    static createFrom(source: any = {}) {
	        return new Span(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.parentId = source["parentId"];
	        this.name = source["name"];
	        this.kind = source["kind"];
	        this.status = source["status"];
	        this.source = source["source"];
	        this.startMs = source["startMs"];
	        this.durationMs = source["durationMs"];
	        this.attributes = source["attributes"];
	    }
	}
	export class TokenCoverage {
	    covered: number;
	    turns: number;
	    status: string;
	
	    static createFrom(source: any = {}) {
	        return new TokenCoverage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.covered = source["covered"];
	        this.turns = source["turns"];
	        this.status = source["status"];
	    }
	}
	export class Totals {
	    records: number;
	    costedRecords: number;
	    uncachedInputTokens?: number;
	    cacheReadTokens?: number;
	    cacheCreationTokens?: number;
	    outputTokens?: number;
	    reasoningTokens?: number;
	    costMicroUsd?: number;
	    costCoverage: string;
	    simulated: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Totals(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.records = source["records"];
	        this.costedRecords = source["costedRecords"];
	        this.uncachedInputTokens = source["uncachedInputTokens"];
	        this.cacheReadTokens = source["cacheReadTokens"];
	        this.cacheCreationTokens = source["cacheCreationTokens"];
	        this.outputTokens = source["outputTokens"];
	        this.reasoningTokens = source["reasoningTokens"];
	        this.costMicroUsd = source["costMicroUsd"];
	        this.costCoverage = source["costCoverage"];
	        this.simulated = source["simulated"];
	    }
	}
	export class Attempt {
	    attempt: number;
	    status: string;
	    finalized: boolean;
	    startedAt: string;
	    endedAt: string;
	    durationMs?: number;
	    spanCount: number;
	    totals: Totals;
	    tokenCoverage: TokenCoverage;
	    traceId: string;
	    spans: Span[];
	    events: Event[];
	    usage: Usage[];
	    context: ContextItem[];
	    configurations: Configuration[];
	    budget?: Budget;
	    truncated: string[];
	    completeness: Completeness;
	
	    static createFrom(source: any = {}) {
	        return new Attempt(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.attempt = source["attempt"];
	        this.status = source["status"];
	        this.finalized = source["finalized"];
	        this.startedAt = source["startedAt"];
	        this.endedAt = source["endedAt"];
	        this.durationMs = source["durationMs"];
	        this.spanCount = source["spanCount"];
	        this.totals = this.convertValues(source["totals"], Totals);
	        this.tokenCoverage = this.convertValues(source["tokenCoverage"], TokenCoverage);
	        this.traceId = source["traceId"];
	        this.spans = this.convertValues(source["spans"], Span);
	        this.events = this.convertValues(source["events"], Event);
	        this.usage = this.convertValues(source["usage"], Usage);
	        this.context = this.convertValues(source["context"], ContextItem);
	        this.configurations = this.convertValues(source["configurations"], Configuration);
	        this.budget = this.convertValues(source["budget"], Budget);
	        this.truncated = source["truncated"];
	        this.completeness = this.convertValues(source["completeness"], Completeness);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class AttemptSummary {
	    attempt: number;
	    status: string;
	    finalized: boolean;
	    startedAt: string;
	    endedAt: string;
	    durationMs?: number;
	    spanCount: number;
	    totals: Totals;
	
	    static createFrom(source: any = {}) {
	        return new AttemptSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.attempt = source["attempt"];
	        this.status = source["status"];
	        this.finalized = source["finalized"];
	        this.startedAt = source["startedAt"];
	        this.endedAt = source["endedAt"];
	        this.durationMs = source["durationMs"];
	        this.spanCount = source["spanCount"];
	        this.totals = this.convertValues(source["totals"], Totals);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class ChatInfo {
	    projectId: number;
	    agentId: number;
	    conversationId: number;
	    agent: string;
	    harness: string;
	    title: string;
	
	    static createFrom(source: any = {}) {
	        return new ChatInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.projectId = source["projectId"];
	        this.agentId = source["agentId"];
	        this.conversationId = source["conversationId"];
	        this.agent = source["agent"];
	        this.harness = source["harness"];
	        this.title = source["title"];
	    }
	}
	export class ChatTraceSummary {
	    chat: ChatInfo;
	    summary: AttemptSummary;
	
	    static createFrom(source: any = {}) {
	        return new ChatTraceSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.chat = this.convertValues(source["chat"], ChatInfo);
	        this.summary = this.convertValues(source["summary"], AttemptSummary);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	
	
	export class IssueInfo {
	    id: number;
	    key: string;
	    title: string;
	    phase: string;
	    active: boolean;
	    currentAttempt: number;
	    assignee: string;
	    reviewer: string;
	    repositoryCount: number;
	
	    static createFrom(source: any = {}) {
	        return new IssueInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.key = source["key"];
	        this.title = source["title"];
	        this.phase = source["phase"];
	        this.active = source["active"];
	        this.currentAttempt = source["currentAttempt"];
	        this.assignee = source["assignee"];
	        this.reviewer = source["reviewer"];
	        this.repositoryCount = source["repositoryCount"];
	    }
	}
	export class Observability {
	    state: string;
	    reasons: string[];
	    harnesses: Record<string, string>;
	    admitted: number;
	    rejected: number;
	    duplicates: number;
	    uncorrelated: number;
	    persisted: number;
	    pending: number;
	    failed: number;
	    dropped: number;
	    abandoned: number;
	
	    static createFrom(source: any = {}) {
	        return new Observability(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.state = source["state"];
	        this.reasons = source["reasons"];
	        this.harnesses = source["harnesses"];
	        this.admitted = source["admitted"];
	        this.rejected = source["rejected"];
	        this.duplicates = source["duplicates"];
	        this.uncorrelated = source["uncorrelated"];
	        this.persisted = source["persisted"];
	        this.pending = source["pending"];
	        this.failed = source["failed"];
	        this.dropped = source["dropped"];
	        this.abandoned = source["abandoned"];
	    }
	}
	
	
	
	
	export class View {
	    schemaVersion: number;
	    origin: string;
	    chat?: ChatInfo;
	    available: boolean;
	    reason: string;
	    issue: IssueInfo;
	    attempts: AttemptSummary[];
	    attempt?: Attempt;
	    pipeline?: Observability;
	
	    static createFrom(source: any = {}) {
	        return new View(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.schemaVersion = source["schemaVersion"];
	        this.origin = source["origin"];
	        this.chat = this.convertValues(source["chat"], ChatInfo);
	        this.available = source["available"];
	        this.reason = source["reason"];
	        this.issue = this.convertValues(source["issue"], IssueInfo);
	        this.attempts = this.convertValues(source["attempts"], AttemptSummary);
	        this.attempt = this.convertValues(source["attempt"], Attempt);
	        this.pipeline = this.convertValues(source["pipeline"], Observability);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace work {
	
	export class Issue {
	    id: number;
	    key: string;
	    project_id: number;
	    assignee_id?: number;
	    reviewer_id?: number;
	    title: string;
	    description: string;
	    priority: string;
	    status: string;
	    workspace_policy: string;
	    commit_policy: string;
	    scope: models.IssueScope;
	    objective_id?: number;
	    approval_id?: number;
	    depends_on: number[];
	    version: number;
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    updated_at: any;
	    comments: models.IssueComment[];
	    activities: models.IssueActivity[];
	
	    static createFrom(source: any = {}) {
	        return new Issue(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.key = source["key"];
	        this.project_id = source["project_id"];
	        this.assignee_id = source["assignee_id"];
	        this.reviewer_id = source["reviewer_id"];
	        this.title = source["title"];
	        this.description = source["description"];
	        this.priority = source["priority"];
	        this.status = source["status"];
	        this.workspace_policy = source["workspace_policy"];
	        this.commit_policy = source["commit_policy"];
	        this.scope = this.convertValues(source["scope"], models.IssueScope);
	        this.objective_id = source["objective_id"];
	        this.approval_id = source["approval_id"];
	        this.depends_on = source["depends_on"];
	        this.version = source["version"];
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
	        this.comments = this.convertValues(source["comments"], models.IssueComment);
	        this.activities = this.convertValues(source["activities"], models.IssueActivity);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}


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

export namespace agent {
	
	export class ContextMetrics {
	    roleBytes: number;
	    knowledgeBytes: number;
	    indexBytes: number;
	    configurationBytes: number;
	    selectedDocuments: number;
	    availableDocuments: number;
	    injectedDocuments: number;
	    bootstrapBytes: number;
	    injectedBootstrapBytes: number;
	    phasePromptBytes: number;
	    resumed: boolean;
	    nativeRequests?: number;
	    nativeToolCalls: number;
	    mcpRequestBytes: number;
	    mcpResponseBytes: number;
	    knowledgeReads: number;
	    repeatedKnowledgeReads: number;
	
	    static createFrom(source: any = {}) {
	        return new ContextMetrics(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.roleBytes = source["roleBytes"];
	        this.knowledgeBytes = source["knowledgeBytes"];
	        this.indexBytes = source["indexBytes"];
	        this.configurationBytes = source["configurationBytes"];
	        this.selectedDocuments = source["selectedDocuments"];
	        this.availableDocuments = source["availableDocuments"];
	        this.injectedDocuments = source["injectedDocuments"];
	        this.bootstrapBytes = source["bootstrapBytes"];
	        this.injectedBootstrapBytes = source["injectedBootstrapBytes"];
	        this.phasePromptBytes = source["phasePromptBytes"];
	        this.resumed = source["resumed"];
	        this.nativeRequests = source["nativeRequests"];
	        this.nativeToolCalls = source["nativeToolCalls"];
	        this.mcpRequestBytes = source["mcpRequestBytes"];
	        this.mcpResponseBytes = source["mcpResponseBytes"];
	        this.knowledgeReads = source["knowledgeReads"];
	        this.repeatedKnowledgeReads = source["repeatedKnowledgeReads"];
	    }
	}
	export class NativeLaunch {
	    skillOverrides?: Record<string, string>;
	    alwaysLoadCollaborationTools?: boolean;
	    codexConfig?: string[];
	
	    static createFrom(source: any = {}) {
	        return new NativeLaunch(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.skillOverrides = source["skillOverrides"];
	        this.alwaysLoadCollaborationTools = source["alwaysLoadCollaborationTools"];
	        this.codexConfig = source["codexConfig"];
	    }
	}

}

export namespace chat {
	
	export class Block {
	    kind: string;
	    text?: string;
	    id?: string;
	    label?: string;
	    status?: string;
	    output?: string;
	
	    static createFrom(source: any = {}) {
	        return new Block(source);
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
	export class Message {
	    role: string;
	    author: string;
	    body: string;
	    blocks: Block[];
	    error: string;
	    at: string;
	
	    static createFrom(source: any = {}) {
	        return new Message(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.role = source["role"];
	        this.author = source["author"];
	        this.body = source["body"];
	        this.blocks = this.convertValues(source["blocks"], Block);
	        this.error = source["error"];
	        this.at = source["at"];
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
	export class Conversation {
	    agentId: string;
	    harness: string;
	    projectId: string;
	    repositoryDir: string;
	    lastSession: number[];
	    messages: Message[];
	
	    static createFrom(source: any = {}) {
	        return new Conversation(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.agentId = source["agentId"];
	        this.harness = source["harness"];
	        this.projectId = source["projectId"];
	        this.repositoryDir = source["repositoryDir"];
	        this.lastSession = source["lastSession"];
	        this.messages = this.convertValues(source["messages"], Message);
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
	export class Key {
	    agentId: string;
	    harness: string;
	    projectId: string;
	
	    static createFrom(source: any = {}) {
	        return new Key(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.agentId = source["agentId"];
	        this.harness = source["harness"];
	        this.projectId = source["projectId"];
	    }
	}
	
	export class ProviderUsage {
	    provider: string;
	    replies: number;
	    inputTokens: number;
	    cacheReadTokens: number;
	    cacheWriteTokens: number;
	    outputTokens: number;
	    costReplies: number;
	    costUsd: number;
	
	    static createFrom(source: any = {}) {
	        return new ProviderUsage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.provider = source["provider"];
	        this.replies = source["replies"];
	        this.inputTokens = source["inputTokens"];
	        this.cacheReadTokens = source["cacheReadTokens"];
	        this.cacheWriteTokens = source["cacheWriteTokens"];
	        this.outputTokens = source["outputTokens"];
	        this.costReplies = source["costReplies"];
	        this.costUsd = source["costUsd"];
	    }
	}
	export class Result {
	    output: string;
	    error: string;
	    runId?: string;
	    estimatedContextTokens?: number;
	    knowledgeEvents?: knowledge.KnowledgeTraceEvent[];
	    sessionId?: string;
	    sessionReused?: boolean;
	    sessionResumed?: boolean;
	    commands: acp.AvailableCommand[];
	    acpUsage?: acp.Usage;
	    acpContext?: acp.SessionUsageUpdate;
	
	    static createFrom(source: any = {}) {
	        return new Result(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.output = source["output"];
	        this.error = source["error"];
	        this.runId = source["runId"];
	        this.estimatedContextTokens = source["estimatedContextTokens"];
	        this.knowledgeEvents = this.convertValues(source["knowledgeEvents"], knowledge.KnowledgeTraceEvent);
	        this.sessionId = source["sessionId"];
	        this.sessionReused = source["sessionReused"];
	        this.sessionResumed = source["sessionResumed"];
	        this.commands = this.convertValues(source["commands"], acp.AvailableCommand);
	        this.acpUsage = this.convertValues(source["acpUsage"], acp.Usage);
	        this.acpContext = this.convertValues(source["acpContext"], acp.SessionUsageUpdate);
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
	    Provider: string;
	    Source: string;
	    Input?: number;
	    CacheRead?: number;
	    CacheWrite?: number;
	    Output?: number;
	    SessionCost?: number;
	    SessionReused: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Usage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Provider = source["Provider"];
	        this.Source = source["Source"];
	        this.Input = source["Input"];
	        this.CacheRead = source["CacheRead"];
	        this.CacheWrite = source["CacheWrite"];
	        this.Output = source["Output"];
	        this.SessionCost = source["SessionCost"];
	        this.SessionReused = source["SessionReused"];
	    }
	}
	export class UsageSummary {
	    providers: ProviderUsage[];
	    unrecorded: number;
	
	    static createFrom(source: any = {}) {
	        return new UsageSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.providers = this.convertValues(source["providers"], ProviderUsage);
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

}

export namespace collaboration {
	
	export class ConversationAttempt {
	    attempt: number;
	    messages: number;
	    lastSeq: number;
	
	    static createFrom(source: any = {}) {
	        return new ConversationAttempt(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.attempt = source["attempt"];
	        this.messages = source["messages"];
	        this.lastSeq = source["lastSeq"];
	    }
	}
	export class MessageDelivery {
	    recipient: string;
	    status: string;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new MessageDelivery(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.recipient = source["recipient"];
	        this.status = source["status"];
	        this.error = source["error"];
	    }
	}
	export class ConversationMessage {
	    attempt: number;
	    seq: number;
	    from: string;
	    to: string;
	    body: string;
	    at: string;
	    requestId?: string;
	    fromName?: string;
	    fromHarness?: string;
	    fromDuty?: string;
	    deliveries?: MessageDelivery[];
	
	    static createFrom(source: any = {}) {
	        return new ConversationMessage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.attempt = source["attempt"];
	        this.seq = source["seq"];
	        this.from = source["from"];
	        this.to = source["to"];
	        this.body = source["body"];
	        this.at = source["at"];
	        this.requestId = source["requestId"];
	        this.fromName = source["fromName"];
	        this.fromHarness = source["fromHarness"];
	        this.fromDuty = source["fromDuty"];
	        this.deliveries = this.convertValues(source["deliveries"], MessageDelivery);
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
	    issueId: string;
	    attempt: number;
	    attempts: ConversationAttempt[];
	    messages: ConversationMessage[];
	    hasMore: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ConversationPage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.issueId = source["issueId"];
	        this.attempt = source["attempt"];
	        this.attempts = this.convertValues(source["attempts"], ConversationAttempt);
	        this.messages = this.convertValues(source["messages"], ConversationMessage);
	        this.hasMore = source["hasMore"];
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
	
	export class Review {
	    id: string;
	    objective_id: string;
	    reviewer: string;
	    turn_id: string;
	    verdict: string;
	    summary: string;
	    verification: string;
	    created_at: string;
	
	    static createFrom(source: any = {}) {
	        return new Review(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.objective_id = source["objective_id"];
	        this.reviewer = source["reviewer"];
	        this.turn_id = source["turn_id"];
	        this.verdict = source["verdict"];
	        this.summary = source["summary"];
	        this.verification = source["verification"];
	        this.created_at = source["created_at"];
	    }
	}

}

export namespace configuration {
	
	export class DesktopSettings {
	    budgetCents: number;
	    currency: string;
	    budgetEnforcement: string;
	    nativeProfile: string;
	    knowledgeLoading: string;
	
	    static createFrom(source: any = {}) {
	        return new DesktopSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.budgetCents = source["budgetCents"];
	        this.currency = source["currency"];
	        this.budgetEnforcement = source["budgetEnforcement"];
	        this.nativeProfile = source["nativeProfile"];
	        this.knowledgeLoading = source["knowledgeLoading"];
	    }
	}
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
	
	export class Dependency {
	    upstream: string;
	    downstream: string;
	    kinds: string[];
	    module: string;
	    version: string;
	
	    static createFrom(source: any = {}) {
	        return new Dependency(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.upstream = source["upstream"];
	        this.downstream = source["downstream"];
	        this.kinds = source["kinds"];
	        this.module = source["module"];
	        this.version = source["version"];
	    }
	}
	export class EventView {
	    id: string;
	    text: string;
	    at: string;
	    repository?: string;
	    kind: string;
	    status?: string;
	
	    static createFrom(source: any = {}) {
	        return new EventView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.text = source["text"];
	        this.at = source["at"];
	        this.repository = source["repository"];
	        this.kind = source["kind"];
	        this.status = source["status"];
	    }
	}
	export class GateView {
	    label: string;
	    status: string;
	    upstreamPath: string;
	    kind: string;
	
	    static createFrom(source: any = {}) {
	        return new GateView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.label = source["label"];
	        this.status = source["status"];
	        this.upstreamPath = source["upstreamPath"];
	        this.kind = source["kind"];
	    }
	}
	export class RecoveryView {
	    retryAllowed: boolean;
	    reason: string;
	    nextAction: string;
	    revision: string;
	
	    static createFrom(source: any = {}) {
	        return new RecoveryView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.retryAllowed = source["retryAllowed"];
	        this.reason = source["reason"];
	        this.nextAction = source["nextAction"];
	        this.revision = source["revision"];
	    }
	}
	export class RepositoryView {
	    path: string;
	    name: string;
	    status: string;
	    stage: number;
	    recovery?: RecoveryView;
	    targetBranch: string;
	    blocker?: string;
	    branch: string;
	    commit?: string;
	    patchPath?: string;
	    prUrl?: string;
	    prHead?: string;
	    ci?: string;
	    approvals?: string;
	    protection?: string;
	    mergeAuthorizedHead?: string;
	    dependencies: GateView[];
	
	    static createFrom(source: any = {}) {
	        return new RepositoryView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.name = source["name"];
	        this.status = source["status"];
	        this.stage = source["stage"];
	        this.recovery = this.convertValues(source["recovery"], RecoveryView);
	        this.targetBranch = source["targetBranch"];
	        this.blocker = source["blocker"];
	        this.branch = source["branch"];
	        this.commit = source["commit"];
	        this.patchPath = source["patchPath"];
	        this.prUrl = source["prUrl"];
	        this.prHead = source["prHead"];
	        this.ci = source["ci"];
	        this.approvals = source["approvals"];
	        this.protection = source["protection"];
	        this.mergeAuthorizedHead = source["mergeAuthorizedHead"];
	        this.dependencies = this.convertValues(source["dependencies"], GateView);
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
	export class GroupView {
	    id: string;
	    issueId: string;
	    attempt: number;
	    status: string;
	    policy: string;
	    acceptedAt?: string;
	    completedAt?: string;
	    remoteAuthorized: boolean;
	    stages: string[][];
	    repositories: RepositoryView[];
	    events: EventView[];
	
	    static createFrom(source: any = {}) {
	        return new GroupView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.issueId = source["issueId"];
	        this.attempt = source["attempt"];
	        this.status = source["status"];
	        this.policy = source["policy"];
	        this.acceptedAt = source["acceptedAt"];
	        this.completedAt = source["completedAt"];
	        this.remoteAuthorized = source["remoteAuthorized"];
	        this.stages = source["stages"];
	        this.repositories = this.convertValues(source["repositories"], RepositoryView);
	        this.events = this.convertValues(source["events"], EventView);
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
	export class PlanRepositoryView {
	    path: string;
	    targetBranch: string;
	    deliveryBranch: string;
	    dependencies: GateView[];
	
	    static createFrom(source: any = {}) {
	        return new PlanRepositoryView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.targetBranch = source["targetBranch"];
	        this.deliveryBranch = source["deliveryBranch"];
	        this.dependencies = this.convertValues(source["dependencies"], GateView);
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
	export class PlanView {
	    revision: string;
	    policy: string;
	    stages: string[][];
	    repositories: PlanRepositoryView[];
	    blockers: string[];
	
	    static createFrom(source: any = {}) {
	        return new PlanView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.revision = source["revision"];
	        this.policy = source["policy"];
	        this.stages = source["stages"];
	        this.repositories = this.convertValues(source["repositories"], PlanRepositoryView);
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
	

}

export namespace desktop {
	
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

}

export namespace doctor {
	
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
	
	    static createFrom(source: any = {}) {
	        return new MCPServer(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.source = source["source"];
	        this.scope = source["scope"];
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
	
	    static createFrom(source: any = {}) {
	        return new Plugin(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.scope = source["scope"];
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
	export class Source {
	    root: string;
	    repository: string;
	    ref: string;
	    manifest: string;
	
	    static createFrom(source: any = {}) {
	        return new Source(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.root = source["root"];
	        this.repository = source["repository"];
	        this.ref = source["ref"];
	        this.manifest = source["manifest"];
	    }
	}

}

export namespace project {
	
	export class Repository {
	    id: string;
	    name: string;
	    path: string;
	
	    static createFrom(source: any = {}) {
	        return new Repository(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.path = source["path"];
	    }
	}
	export class ProjectEnvironment {
	    name: string;
	    access: string;
	    target: string;
	    tools: string;
	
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
	    notes: string;
	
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
	    application: string;
	    architecture: string;
	    languages: string;
	    frameworks: string;
	    storage: string;
	    capabilities: string;
	    exclude: string;
	    instructions: string;
	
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
	export class Project {
	    id: string;
	    name: string;
	    description: string;
	    issuePrefix: string;
	    profile: ProjectProfile;
	    sources: Record<string, Array<string>>;
	    tools: Record<string, ProjectTool>;
	    environments: ProjectEnvironment[];
	    repositories: Repository[];
	    defaultRepository: string;
	    knowledge: Record<string, string>;
	    deliveryPolicy: string;
	    deliveryDependencies: delivery.Dependency[];
	
	    static createFrom(source: any = {}) {
	        return new Project(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.description = source["description"];
	        this.issuePrefix = source["issuePrefix"];
	        this.profile = this.convertValues(source["profile"], ProjectProfile);
	        this.sources = source["sources"];
	        this.tools = this.convertValues(source["tools"], ProjectTool, true);
	        this.environments = this.convertValues(source["environments"], ProjectEnvironment);
	        this.repositories = this.convertValues(source["repositories"], Repository);
	        this.defaultRepository = source["defaultRepository"];
	        this.knowledge = source["knowledge"];
	        this.deliveryPolicy = source["deliveryPolicy"];
	        this.deliveryDependencies = this.convertValues(source["deliveryDependencies"], delivery.Dependency);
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

export namespace runtime {
	
	export class ExecutionContextPreview {
	    agentId: string;
	    agentName: string;
	    harness: string;
	    role: string;
	    roleInstructions: string;
	    globalDocuments: Record<string, string>;
	    assigned: string[];
	    assignedGroups: string[];
	    knowledgeRoot: string;
	    knowledgeVersion: string;
	    knowledgeStatus: string;
	    knowledgeRevision: string;
	    bootstrapContent: string;
	    knowledgeIndex: string;
	    loadedDocuments: string[];
	    availableDocuments: string[];
	    projectId?: string;
	    projectName?: string;
	    projectProfile?: project.ProjectProfile;
	    projectTools?: Record<string, project.ProjectTool>;
	    projectEnvironments?: project.ProjectEnvironment[];
	    projectSources?: Record<string, Array<string>>;
	    projectRepositories?: project.Repository[];
	    projectKnowledge?: Record<string, string>;
	    effectiveInstructions: string;
	    contextDigest: string;
	    estimatedTokens: number;
	    builtAt: string;
	    issueSpecificNote: string;
	
	    static createFrom(source: any = {}) {
	        return new ExecutionContextPreview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.agentId = source["agentId"];
	        this.agentName = source["agentName"];
	        this.harness = source["harness"];
	        this.role = source["role"];
	        this.roleInstructions = source["roleInstructions"];
	        this.globalDocuments = source["globalDocuments"];
	        this.assigned = source["assigned"];
	        this.assignedGroups = source["assignedGroups"];
	        this.knowledgeRoot = source["knowledgeRoot"];
	        this.knowledgeVersion = source["knowledgeVersion"];
	        this.knowledgeStatus = source["knowledgeStatus"];
	        this.knowledgeRevision = source["knowledgeRevision"];
	        this.bootstrapContent = source["bootstrapContent"];
	        this.knowledgeIndex = source["knowledgeIndex"];
	        this.loadedDocuments = source["loadedDocuments"];
	        this.availableDocuments = source["availableDocuments"];
	        this.projectId = source["projectId"];
	        this.projectName = source["projectName"];
	        this.projectProfile = this.convertValues(source["projectProfile"], project.ProjectProfile);
	        this.projectTools = this.convertValues(source["projectTools"], project.ProjectTool, true);
	        this.projectEnvironments = this.convertValues(source["projectEnvironments"], project.ProjectEnvironment);
	        this.projectSources = source["projectSources"];
	        this.projectRepositories = this.convertValues(source["projectRepositories"], project.Repository);
	        this.projectKnowledge = source["projectKnowledge"];
	        this.effectiveInstructions = source["effectiveInstructions"];
	        this.contextDigest = source["contextDigest"];
	        this.estimatedTokens = source["estimatedTokens"];
	        this.builtAt = source["builtAt"];
	        this.issueSpecificNote = source["issueSpecificNote"];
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
	    refusal?: string;
	
	    static createFrom(source: any = {}) {
	        return new LaunchPreview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.profile = source["profile"];
	        this.fingerprint = source["fingerprint"];
	        this.native = this.convertValues(source["native"], agent.NativeLaunch);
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

}

export namespace team {
	
	export class AgentActivity {
	    agentId: string;
	    runs: number;
	    lastActive: string;
	
	    static createFrom(source: any = {}) {
	        return new AgentActivity(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.agentId = source["agentId"];
	        this.runs = source["runs"];
	        this.lastActive = source["lastActive"];
	    }
	}
	export class Profile {
	    id: string;
	    name: string;
	    username: string;
	    role: string;
	    harness: string;
	    model: string;
	    effort?: string;
	    knowledgeRoot: string;
	    languages: string[];
	    assigned: string[];
	    assignedGroups: string[];
	
	    static createFrom(source: any = {}) {
	        return new Profile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.username = source["username"];
	        this.role = source["role"];
	        this.harness = source["harness"];
	        this.model = source["model"];
	        this.effort = source["effort"];
	        this.knowledgeRoot = source["knowledgeRoot"];
	        this.languages = source["languages"];
	        this.assigned = source["assigned"];
	        this.assignedGroups = source["assignedGroups"];
	    }
	}
	export class RoleRecord {
	    name: string;
	    instructions: string;
	    origin: string;
	    sourceId: string;
	    stableId: string;
	    version: string;
	    revision: string;
	    checksum: string;
	    retired: boolean;
	
	    static createFrom(source: any = {}) {
	        return new RoleRecord(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.instructions = source["instructions"];
	        this.origin = source["origin"];
	        this.sourceId = source["sourceId"];
	        this.stableId = source["stableId"];
	        this.version = source["version"];
	        this.revision = source["revision"];
	        this.checksum = source["checksum"];
	        this.retired = source["retired"];
	    }
	}

}

export namespace tracer {
	
	export class Acceptance {
	    id: string;
	    spanId: string;
	    criterion: string;
	    verdict: string;
	
	    static createFrom(source: any = {}) {
	        return new Acceptance(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.spanId = source["spanId"];
	        this.criterion = source["criterion"];
	        this.verdict = source["verdict"];
	    }
	}
	export class Access {
	    turnId: string;
	    contextId: string;
	
	    static createFrom(source: any = {}) {
	        return new Access(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.turnId = source["turnId"];
	        this.contextId = source["contextId"];
	    }
	}
	export class Agent {
	    id: string;
	    agentId: string;
	    role: string;
	    harness: string;
	
	    static createFrom(source: any = {}) {
	        return new Agent(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.agentId = source["agentId"];
	        this.role = source["role"];
	        this.harness = source["harness"];
	    }
	}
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
	export class Delivery {
	    id: string;
	    spanId: string;
	    kind: string;
	    ref: string;
	
	    static createFrom(source: any = {}) {
	        return new Delivery(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.spanId = source["spanId"];
	        this.kind = source["kind"];
	        this.ref = source["ref"];
	    }
	}
	export class Turn {
	    id: string;
	    agentId: string;
	    spanId: string;
	    ordinal: number;
	    phase: string;
	    status: string;
	    startMs: number;
	    durationMs?: number;
	
	    static createFrom(source: any = {}) {
	        return new Turn(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.agentId = source["agentId"];
	        this.spanId = source["spanId"];
	        this.ordinal = source["ordinal"];
	        this.phase = source["phase"];
	        this.status = source["status"];
	        this.startMs = source["startMs"];
	        this.durationMs = source["durationMs"];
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
	    provider: string;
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
	        this.provider = source["provider"];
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
	    agents: Agent[];
	    turns: Turn[];
	    knowledge: Access[];
	    acceptance: Acceptance[];
	    delivery: Delivery[];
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
	        this.agents = this.convertValues(source["agents"], Agent);
	        this.turns = this.convertValues(source["turns"], Turn);
	        this.knowledge = this.convertValues(source["knowledge"], Access);
	        this.acceptance = this.convertValues(source["acceptance"], Acceptance);
	        this.delivery = this.convertValues(source["delivery"], Delivery);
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
	
	
	
	
	
	
	export class IssueInfo {
	    id: string;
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
	    providers: Record<string, string>;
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
	        this.providers = source["providers"];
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
	
	export class Comment {
	    id: string;
	    body: string;
	    at: string;
	
	    static createFrom(source: any = {}) {
	        return new Comment(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.body = source["body"];
	        this.at = source["at"];
	    }
	}
	export class StatusChange {
	    from: string;
	    to: string;
	    actor: string;
	    at: string;
	    override?: boolean;
	    reason?: string;
	
	    static createFrom(source: any = {}) {
	        return new StatusChange(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.from = source["from"];
	        this.to = source["to"];
	        this.actor = source["actor"];
	        this.at = source["at"];
	        this.override = source["override"];
	        this.reason = source["reason"];
	    }
	}
	export class ManualCompletion {
	    reason: string;
	    at: string;
	
	    static createFrom(source: any = {}) {
	        return new ManualCompletion(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.reason = source["reason"];
	        this.at = source["at"];
	    }
	}
	export class Issue {
	    id: string;
	    issueKey: string;
	    project: string;
	    title: string;
	    description: string;
	    assignee: string;
	    reviewer: string;
	    repository: string;
	    priority: string;
	    status: string;
	    createdAt: string;
	    revision: number;
	    workspacePolicy: string;
	    commitPolicy: string;
	    comments: Comment[];
	    completions?: ManualCompletion[];
	    history?: StatusChange[];
	
	    static createFrom(source: any = {}) {
	        return new Issue(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.issueKey = source["issueKey"];
	        this.project = source["project"];
	        this.title = source["title"];
	        this.description = source["description"];
	        this.assignee = source["assignee"];
	        this.reviewer = source["reviewer"];
	        this.repository = source["repository"];
	        this.priority = source["priority"];
	        this.status = source["status"];
	        this.createdAt = source["createdAt"];
	        this.revision = source["revision"];
	        this.workspacePolicy = source["workspacePolicy"];
	        this.commitPolicy = source["commitPolicy"];
	        this.comments = this.convertValues(source["comments"], Comment);
	        this.completions = this.convertValues(source["completions"], ManualCompletion);
	        this.history = this.convertValues(source["history"], StatusChange);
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

export namespace workflow {
	
	export class Activity {
	    seq: number;
	    at: string;
	    kind: string;
	    actor: string;
	    text: string;
	
	    static createFrom(source: any = {}) {
	        return new Activity(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.seq = source["seq"];
	        this.at = source["at"];
	        this.kind = source["kind"];
	        this.actor = source["actor"];
	        this.text = source["text"];
	    }
	}
	export class AgentRef {
	    id: string;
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
	    partial: number;
	    inputTokens: number;
	    cacheRead: number;
	    cacheWrite: number;
	    outputTokens: number;
	
	    static createFrom(source: any = {}) {
	        return new Aggregate(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.turns = source["turns"];
	        this.purposes = this.convertValues(source["purposes"], PurposeCount);
	        this.finished = source["finished"];
	        this.reported = source["reported"];
	        this.partial = source["partial"];
	        this.inputTokens = source["inputTokens"];
	        this.cacheRead = source["cacheRead"];
	        this.cacheWrite = source["cacheWrite"];
	        this.outputTokens = source["outputTokens"];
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
	export class Command {
	    turnId: string;
	    duty: string;
	    agentName: string;
	    command: string;
	    exitCode?: number;
	    failed: boolean;
	    succeeded: boolean;
	    background: boolean;
	    test: boolean;
	    output: string;
	    at: string;
	    source?: string;
	    batchIndex?: number;
	    batchSize?: number;
	
	    static createFrom(source: any = {}) {
	        return new Command(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.turnId = source["turnId"];
	        this.duty = source["duty"];
	        this.agentName = source["agentName"];
	        this.command = source["command"];
	        this.exitCode = source["exitCode"];
	        this.failed = source["failed"];
	        this.succeeded = source["succeeded"];
	        this.background = source["background"];
	        this.test = source["test"];
	        this.output = source["output"];
	        this.at = source["at"];
	        this.source = source["source"];
	        this.batchIndex = source["batchIndex"];
	        this.batchSize = source["batchSize"];
	    }
	}
	export class CommentResult {
	    delivery: string;
	    recipients: string[];
	
	    static createFrom(source: any = {}) {
	        return new CommentResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.delivery = source["delivery"];
	        this.recipients = source["recipients"];
	    }
	}
	export class DeliveryChoice {
	    policy: string;
	    planRevision: string;
	    remoteAuthorized: boolean;
	    dependencyConfirmed: boolean;
	
	    static createFrom(source: any = {}) {
	        return new DeliveryChoice(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.policy = source["policy"];
	        this.planRevision = source["planRevision"];
	        this.remoteAuthorized = source["remoteAuthorized"];
	        this.dependencyConfirmed = source["dependencyConfirmed"];
	    }
	}
	export class Usage {
	    model: string;
	    uncachedInput?: number;
	    reasoning?: number;
	    costKind: string;
	    inputTokens?: number;
	    cacheRead?: number;
	    cacheWrite?: number;
	    outputTokens?: number;
	    costUsd?: number;
	    peakContext?: number;
	    partial?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Usage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.model = source["model"];
	        this.uncachedInput = source["uncachedInput"];
	        this.reasoning = source["reasoning"];
	        this.costKind = source["costKind"];
	        this.inputTokens = source["inputTokens"];
	        this.cacheRead = source["cacheRead"];
	        this.cacheWrite = source["cacheWrite"];
	        this.outputTokens = source["outputTokens"];
	        this.costUsd = source["costUsd"];
	        this.peakContext = source["peakContext"];
	        this.partial = source["partial"];
	    }
	}
	export class Run {
	    turnId: string;
	    attempt: number;
	    current: boolean;
	    context: agent.ContextMetrics;
	    duty: string;
	    agentId: string;
	    agentName: string;
	    harness: string;
	    requestedModel?: string;
	    effectiveModel?: string;
	    modelCheck?: string;
	    configuredEffort?: string;
	    requestedEffort?: string;
	    effectiveEffort?: string;
	    effortCheck?: string;
	    binaryVersion?: string;
	    nativeProfile?: string;
	    transport?: string;
	    transportReason?: string;
	    usageUnverified?: boolean;
	    processRoute?: string;
	    commandTelemetry?: string;
	    commandTelemetryReason?: string;
	    commandsReconciled?: number;
	    purpose: string;
	    state: string;
	    startedAt: string;
	    endedAt: string;
	    error: string;
	    finalText: string;
	    events: number;
	    toolFailures: number;
	    usage: Usage[];
	    knowledgeVersion: string;
	    knowledgeRevision: string;
	    evidencePath: string;
	    evidenceSha256: string;
	    nativeSessionId: string;
	
	    static createFrom(source: any = {}) {
	        return new Run(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.turnId = source["turnId"];
	        this.attempt = source["attempt"];
	        this.current = source["current"];
	        this.context = this.convertValues(source["context"], agent.ContextMetrics);
	        this.duty = source["duty"];
	        this.agentId = source["agentId"];
	        this.agentName = source["agentName"];
	        this.harness = source["harness"];
	        this.requestedModel = source["requestedModel"];
	        this.effectiveModel = source["effectiveModel"];
	        this.modelCheck = source["modelCheck"];
	        this.configuredEffort = source["configuredEffort"];
	        this.requestedEffort = source["requestedEffort"];
	        this.effectiveEffort = source["effectiveEffort"];
	        this.effortCheck = source["effortCheck"];
	        this.binaryVersion = source["binaryVersion"];
	        this.nativeProfile = source["nativeProfile"];
	        this.transport = source["transport"];
	        this.transportReason = source["transportReason"];
	        this.usageUnverified = source["usageUnverified"];
	        this.processRoute = source["processRoute"];
	        this.commandTelemetry = source["commandTelemetry"];
	        this.commandTelemetryReason = source["commandTelemetryReason"];
	        this.commandsReconciled = source["commandsReconciled"];
	        this.purpose = source["purpose"];
	        this.state = source["state"];
	        this.startedAt = source["startedAt"];
	        this.endedAt = source["endedAt"];
	        this.error = source["error"];
	        this.finalText = source["finalText"];
	        this.events = source["events"];
	        this.toolFailures = source["toolFailures"];
	        this.usage = this.convertValues(source["usage"], Usage);
	        this.knowledgeVersion = source["knowledgeVersion"];
	        this.knowledgeRevision = source["knowledgeRevision"];
	        this.evidencePath = source["evidencePath"];
	        this.evidenceSha256 = source["evidenceSha256"];
	        this.nativeSessionId = source["nativeSessionId"];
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
	    id: string;
	    name: string;
	    path: string;
	    baseCommit: string;
	    assigneeDir: string;
	    snapshotCommit: string;
	    files: workspace.File[];
	    patch: string;
	    patchTruncated: boolean;
	    patchSha256: string;
	    patchPath: string;
	    delivery: string;
	
	    static createFrom(source: any = {}) {
	        return new RepositoryState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.path = source["path"];
	        this.baseCommit = source["baseCommit"];
	        this.assigneeDir = source["assigneeDir"];
	        this.snapshotCommit = source["snapshotCommit"];
	        this.files = this.convertValues(source["files"], workspace.File);
	        this.patch = source["patch"];
	        this.patchTruncated = source["patchTruncated"];
	        this.patchSha256 = source["patchSha256"];
	        this.patchPath = source["patchPath"];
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
	export class Execution {
	    issueId: string;
	    issueKey: string;
	    projectId: string;
	    title: string;
	    phase: string;
	    active: boolean;
	    detail: string;
	    error: string;
	    cause?: string;
	    attempt: number;
	    settlementPending: boolean;
	    firstAttempt: number;
	    escalatedAttempts?: number[];
	    metrics: Metrics;
	    reviewRounds: number;
	    maxReviewRounds: number;
	    pendingComments: number;
	    objectiveId: string;
	    assignee: AgentRef;
	    reviewer: AgentRef;
	    repositories: RepositoryState[];
	    runs: Run[];
	    commands: Command[];
	    activity: Activity[];
	    messages: collaboration.ConversationMessage[];
	    reviews: collaboration.Review[];
	    submission?: string;
	    approvedReview: string;
	    acceptedAt: string;
	    acceptNote: string;
	    updatedAt: string;
	
	    static createFrom(source: any = {}) {
	        return new Execution(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.issueId = source["issueId"];
	        this.issueKey = source["issueKey"];
	        this.projectId = source["projectId"];
	        this.title = source["title"];
	        this.phase = source["phase"];
	        this.active = source["active"];
	        this.detail = source["detail"];
	        this.error = source["error"];
	        this.cause = source["cause"];
	        this.attempt = source["attempt"];
	        this.settlementPending = source["settlementPending"];
	        this.firstAttempt = source["firstAttempt"];
	        this.escalatedAttempts = source["escalatedAttempts"];
	        this.metrics = this.convertValues(source["metrics"], Metrics);
	        this.reviewRounds = source["reviewRounds"];
	        this.maxReviewRounds = source["maxReviewRounds"];
	        this.pendingComments = source["pendingComments"];
	        this.objectiveId = source["objectiveId"];
	        this.assignee = this.convertValues(source["assignee"], AgentRef);
	        this.reviewer = this.convertValues(source["reviewer"], AgentRef);
	        this.repositories = this.convertValues(source["repositories"], RepositoryState);
	        this.runs = this.convertValues(source["runs"], Run);
	        this.commands = this.convertValues(source["commands"], Command);
	        this.activity = this.convertValues(source["activity"], Activity);
	        this.messages = this.convertValues(source["messages"], collaboration.ConversationMessage);
	        this.reviews = this.convertValues(source["reviews"], collaboration.Review);
	        this.submission = source["submission"];
	        this.approvedReview = source["approvedReview"];
	        this.acceptedAt = source["acceptedAt"];
	        this.acceptNote = source["acceptNote"];
	        this.updatedAt = source["updatedAt"];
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
	    issueId: string;
	    issueKey: string;
	    projectId: string;
	    projectName: string;
	    title: string;
	    description: string;
	    assigneeId: string;
	    reviewerId: string;
	    workspacePolicy: string;
	    commitPolicy: string;
	    repositories: workspace.Repository[];
	    comments: string[];
	    requestId: string;
	    fresh: boolean;
	
	    static createFrom(source: any = {}) {
	        return new StartRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.issueId = source["issueId"];
	        this.issueKey = source["issueKey"];
	        this.projectId = source["projectId"];
	        this.projectName = source["projectName"];
	        this.title = source["title"];
	        this.description = source["description"];
	        this.assigneeId = source["assigneeId"];
	        this.reviewerId = source["reviewerId"];
	        this.workspacePolicy = source["workspacePolicy"];
	        this.commitPolicy = source["commitPolicy"];
	        this.repositories = this.convertValues(source["repositories"], workspace.Repository);
	        this.comments = source["comments"];
	        this.requestId = source["requestId"];
	        this.fresh = source["fresh"];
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

export namespace workspace {
	
	export class File {
	    path: string;
	    status: string;
	    added: number;
	    deleted: number;
	
	    static createFrom(source: any = {}) {
	        return new File(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.status = source["status"];
	        this.added = source["added"];
	        this.deleted = source["deleted"];
	    }
	}
	export class Repository {
	    id: string;
	    name: string;
	    path: string;
	
	    static createFrom(source: any = {}) {
	        return new Repository(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.path = source["path"];
	    }
	}

}


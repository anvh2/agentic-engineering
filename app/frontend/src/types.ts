import type { KnowledgePack } from "./services/knowledge-source";
export type Agent = "Claude" | "Codex";
export interface ProjectProfile { application:string; architecture:string; languages:string; frameworks:string; storage:string; capabilities:string; exclude:string; instructions:string }
export interface Project { profile?: ProjectProfile; sources?: Record<string,string[]>; tools?: Record<string,{enabled:boolean;notes:string}>; environments?: {name:string;access:string;target:string;tools:string}[]; id: string; name: string; description: string; repos: string[]; defaultRepo?: string; knowledge: Record<string,string> }
export interface Repository { id: string; name: string; path: string }
export interface Task { text: string; done: boolean }
export interface Objective { id: string; project: string; title: string; description: string; criteria: string; status: string; repos: string[]; assignments: Record<Agent,string>; tasks: Task[] }
export interface Session { id: string; objective: string; agent: string; role: string; task: string; status: string; tokens: number; cost: number; context: string }
export interface AppState { agentProfiles?: Record<string,{name?:string;username:string;role:string;harness:Agent;model:string}>; agentKnowledge?: Record<string,string[]>; agentKnowledgeGroups?: Record<string,string[]>; knowledgeDrafts?: Record<string,string>; agentLanguages?: Record<string,string[]>; knowledgePack?: KnowledgePack; projects: Project[]; repos: Repository[]; roles: Record<string,string>; knowledge: Record<string,string>; objectives: Objective[]; sessions: Session[]; messages: {objective:string;agent:string;body:string}[]; decisions: {id:string;objective:string;name:string;reason:string;status:string}[]; settings:{budget:number;approval:boolean} }

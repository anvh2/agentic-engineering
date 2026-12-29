// Navigation only. Palette actions never execute agents or mutate a project.
export const productivityPages = [
 "Overview","Today","Projects","Objectives","Working","Workspace",
 "Pull Requests","Playbooks","Context Handoff","Team","Chat","Engineering DNA","Documents",
 "Sessions","Execution Tracer","Usage & Cost","Runtime Control","Settings",
] as const;
export const visibleProductivityPages=productivityPages.filter(p=>!["Today","Context Handoff","Playbooks","Runtime Control"].includes(p));
export type ProductivityPage = typeof productivityPages[number];
export type ProductivityTarget =
 | {kind:"page";page:ProductivityPage}
 | {kind:"issue"|"issue-chat"|"trace";id:string;project:string}
 | {kind:"project";id:string;tab?:"General"|"Profile"|"Repositories"}
 | {kind:"agent";id:string}
 | {kind:"objective";id:string;project:string}
 | {kind:"new-issue";project:string;status:"TODO"|"BACKLOG";objective?:string};

export function navigateProductivity(target:ProductivityTarget) {
 window.dispatchEvent(new CustomEvent("ae:productivity-navigate",{detail:target}));
}


// Navigation only. Palette actions never execute agents or mutate a project.
export const productivityPages = [
 "Overview","Today","Projects","Objectives","Quick Task","Developer Workspace",
 "Pull Requests","Playbooks","Context Handoff","Team","Chat","Engineering DNA",
 "Sessions","Execution Tracer","Usage & Cost","Runtime Control","Settings",
] as const;
export type ProductivityPage = typeof productivityPages[number];
export type ProductivityTarget =
 | {kind:"page";page:ProductivityPage}
 | {kind:"issue"|"issue-chat"|"trace";id:string;project:string}
 | {kind:"project";id:string;tab?:"General"|"Profile"|"Repositories"}
 | {kind:"agent";id:string}
 | {kind:"new-issue";project:string;status:"TODO"|"BACKLOG"};

export function navigateProductivity(target:ProductivityTarget) {
 window.dispatchEvent(new CustomEvent("ae:productivity-navigate",{detail:target}));
}

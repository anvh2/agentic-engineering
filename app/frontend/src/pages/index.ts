import { renderChat } from "./chat";
import { renderOverview } from "./overview";
import { renderProjects } from "./projects";
import { renderSessions } from "./sessions";
import { renderEngineeringDNA } from "./engineering-dna";
import { renderDocuments } from "./documents";
import { renderObjectives } from "./objectives";
import { renderTeam } from "./team";
import { renderUsageCost } from "./usage-cost";
import { renderSettings } from "./settings";
import type { ViewContext } from "../view-context";
const pages: Record<string,(ctx:ViewContext)=>string> = {"Chat":renderChat,"Overview":renderOverview,"Projects":renderProjects,"Sessions":renderSessions,"Engineering DNA":renderEngineeringDNA,"Objectives":renderObjectives,"Documents":renderDocuments,"Team":renderTeam,"Usage & Cost":renderUsageCost,"Settings":renderSettings};
export function renderPage(ctx:ViewContext):string { return (pages[ctx.nav.page] || pages.Settings)(ctx); }

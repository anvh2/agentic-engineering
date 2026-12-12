// What the M1 Early Access build exposes. A capability set to false keeps its
// code, tests, schema and stored data; only its control is replaced by a
// "Coming soon" note, and the safe default keeps applying. To bring one back,
// set it to true. Remaining work for each is listed in
// docs/v2/evidence/m1-audit-2026-12-12.md (section 4).
export const releaseScope = {
 /** Skill "Review suggestions" guess exclusions from skill names; usage is not measured. */
 skillSuggestions:false,
 /** The NATIVE or LEAN profile choice: no measured benefit; NATIVE is the default and what baselines use. */
 runtimeProfileChoice:false,
 /** The MANIFEST_FIRST or FULL_BOOTSTRAP choice: manifest first is the default. */
 knowledgeLoadingChoice:false,
 /** Editing MCP server or plugin inheritance and exclusion: inventory is read-only. */
 mcpPluginControls:false,
} as const;

/** The one presentation for a capability that is not available yet. */
export const comingSoon=(what:string):string=>'<small class="coming-soon" data-coming-soon>'+what+" · Coming soon</small>";

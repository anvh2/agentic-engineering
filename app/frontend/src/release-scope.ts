export const releaseScope = {
 skillSuggestions:false,
 runtimeProfileChoice:false,
 knowledgeLoadingChoice:false,
 mcpPluginControls:false,
} as const;

export const comingSoon=(what:string):string=>'<small class="coming-soon" data-coming-soon>'+what+" · Coming soon</small>";

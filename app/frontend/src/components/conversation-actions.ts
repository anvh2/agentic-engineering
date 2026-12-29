import {escapeHTML} from "./primitives";

export type ConversationMenuAction = "rename" | "archive" | "restore" | "delete";

export function renderConversationMenu(id:string,archived:boolean,enabled:boolean,agentId=""):string {
 const actions:ConversationMenuAction[]=archived?["restore","delete"]:["rename","archive","delete"];
 return '<details class="conversation-menu"><summary aria-label="Conversation actions" title="Conversation actions">…</summary><div class="conversation-menu-items">'+actions.map(action=>'<button type="button" data-conversation-action="'+action+'" data-conversation-id="'+escapeHTML(id)+'"'+(agentId?' data-conversation-agent="'+escapeHTML(agentId)+'"':"")+''+(enabled?"":" disabled")+'>'+action[0].toUpperCase()+action.slice(1)+'</button>').join("")+'</div></details>';
}

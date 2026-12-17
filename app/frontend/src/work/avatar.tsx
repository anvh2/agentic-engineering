import type {CSSProperties} from "react";
import {agentChatAvatar} from "../services/chat-conversation";

export function WorkAvatar({id,name,harness}:{id?:string;name:string;harness?:string}) {
 if (name==="Unassigned") return <span className="wk-avatar unassigned">–</span>;
 if (name==="Unavailable"||name==="You"||name==="System") return <span className="wk-avatar">{name[0]}</span>;
 const avatar=agentChatAvatar(name,harness,undefined,id);
 const style={"--avatar-fill":avatar.color} as CSSProperties;
 return <span className="wk-avatar personal-avatar" style={style} title={avatar.title}>{avatar.initial}</span>;
}

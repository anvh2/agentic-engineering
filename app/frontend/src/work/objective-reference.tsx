import {useSyncExternalStore} from "react";
import {objectiveOf,objectivesVersion,stageLabel,subscribeObjectives} from "../services/objectives";
import {navigateProductivity} from "../daily/navigation";

// The objective of an issue on a board card: a quiet key that opens it.
export function ObjectiveReference({project,objective}:{project:string;objective:string}){
 useSyncExternalStore(subscribeObjectives,objectivesVersion);
 const found=objectiveOf(project,objective);
 if(!found)return null;
 const open=(event:React.SyntheticEvent)=>{event.stopPropagation();navigateProductivity({kind:"objective",project,id:String(found.id)});};
 return <span role="link" tabIndex={0} className="wk-card-objective" title={found.title+" · "+stageLabel(found.stage)} data-objective-ref={found.id} onClick={open} onKeyDown={event=>{if(event.key==="Enter")open(event)}}>{found.key}</span>;
}

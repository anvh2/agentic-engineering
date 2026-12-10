import {Circle,Plus,X} from "lucide-react";
export type Criterion={id:number;text:string};
export function AcceptanceCriteriaEditor({criteria,add,onEdit,onRemove}:{criteria:Criterion[];add:()=>void;onEdit:(id:number,text:string)=>void;onRemove:(id:number)=>void}){
 return <section className="wk-issue-criteria"><div className="wk-issue-actions"><strong>Acceptance criteria</strong><span className="wk-spacer"/><small>{criteria.length} criteria</small></div>
 {criteria.map(c=><div className="wk-issue-criterion" key={c.id}><Circle size={14}/><input aria-label="Acceptance criterion" placeholder="Define a verifiable outcome..." value={c.text} onKeyDown={e=>{if(e.key==="Enter"&&!e.nativeEvent.isComposing&&!e.metaKey&&!e.ctrlKey&&c.text.trim()){e.preventDefault();add()}}} onChange={e=>onEdit(c.id,e.target.value)}/><button type="button" aria-label="Remove criterion" onClick={()=>onRemove(c.id)}><X size={14}/></button></div>)}
 <textarea id="issue-criteria" hidden readOnly value={criteria.map(c=>c.text.trim()).filter(Boolean).join("\n")}/>
 <button type="button" onClick={add}><Plus size={14}/> Add criterion</button></section>;
}

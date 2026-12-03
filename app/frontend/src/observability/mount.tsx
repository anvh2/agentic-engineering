import {createRoot,type Root} from "react-dom/client";
import {Tracer,Executions} from "./Tracer";
let active:Root|undefined;
export function unmountTracer(){active?.unmount();active=undefined;}
export function mountTracer(node:HTMLElement,issueId:string,attempt=0,projectId="all"){active=createRoot(node);active.render(<Tracer issueId={issueId} initialAttempt={attempt} projectId={projectId}/>);}

export function mountExecutions(node:HTMLElement,projectId:string){active=createRoot(node);active.render(<Executions projectId={projectId}/>);}

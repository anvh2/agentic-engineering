import {createRoot,type Root} from "react-dom/client";
import {Tracer} from "./Tracer";
let active:Root|undefined;
export function unmountTracer(){active?.unmount();active=undefined;}
export function mountTracer(node:HTMLElement,issueId:string){active=createRoot(node);active.render(<Tracer issueId={issueId}/>);}

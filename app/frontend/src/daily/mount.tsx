import {createRoot,type Root} from "react-dom/client";
import {flushSync} from "react-dom";
import type {ViewContext} from "../view-context";
import {Daily,OverviewAttention} from "./Daily";
export {isDailyPage} from "./Daily";
let mounted:Root|undefined;
export function unmountDaily(){if(mounted){mounted.unmount();mounted=undefined}}
export function mountDaily(node:HTMLElement,ctx:ViewContext){mounted=createRoot(node);flushSync(()=>mounted!.render(<Daily ctx={ctx}/>))}


export function mountOverviewAttention(node:HTMLElement,ctx:ViewContext){mounted=createRoot(node);flushSync(()=>mounted!.render(<OverviewAttention ctx={ctx}/>))}

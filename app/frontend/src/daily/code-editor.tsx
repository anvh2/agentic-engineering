import {forwardRef,useEffect,useImperativeHandle,useMemo,useRef,useState} from "react";
import type * as Monaco from "monaco-editor/editor/editor.api";
import {languageOf} from "./workspace-files";

type MonacoApi=typeof Monaco;
let loading:Promise<MonacoApi>|null=null;
/** Loads the bundled editor once; later calls share the same promise. */
export function loadMonaco():Promise<MonacoApi>{
 loading??=import("./monaco-setup").then(m=>m.monaco).catch(error=>{loading=null;throw error});
 return loading;
}

const font="ui-monospace, SFMono-Regular, Menlo, monospace";
const readOnlyMessage={value:"Workspace is read-only: agents own their checkouts, so files are inspected here, not edited."};
const message=(e:unknown)=>e instanceof Error?e.message:String(e);

function modelFor(monaco:MonacoApi,scope:string,path:string,content:string):Monaco.editor.ITextModel{
 const uri=monaco.Uri.from({scheme:"antra",authority:encodeURIComponent(scope).replace(/%/g,"_"),path:"/"+path});
 const existing=monaco.editor.getModel(uri);
 if(existing){if(existing.getValue()!==content)existing.setValue(content);return existing;}
 return monaco.editor.createModel(content,languageOf(path),uri);
}
/** Releases the editor model of a closed tab. */
export function disposeModel(scope:string,path:string){
 void loading?.then(monaco=>monaco.editor.getModel(monaco.Uri.from({scheme:"antra",authority:encodeURIComponent(scope).replace(/%/g,"_"),path:"/"+path}))?.dispose()).catch(()=>{});
}

export interface EditorApi {find():void;gotoLine():void;focus():void;copy():Promise<"selection"|"file">;}
export interface Cursor {line:number;column:number;selected:number}

// Plain, line-numbered text used when the editor bundle cannot load. It keeps
// inspection available; it is not a second editor.
function PlainCode({content}:{content:string}){
 const lines=useMemo(()=>content.split("\n").slice(0,5000),[content]);
 return <div className="ws-code" aria-label="File content">{lines.map((line,i)=><div className="ws-code-line" key={i}><span className="ws-line-number" aria-hidden="true">{i+1}</span><code>{line||" "}</code></div>)}</div>;
}

export const CodeEditor=forwardRef<EditorApi,{scope:string;tabKey:string;path:string;content:string;views:Map<string,unknown>;wordWrap:boolean;onCursor?:(c:Cursor)=>void}>(
function CodeEditor({scope,tabKey,path,content,views,wordWrap,onCursor},ref){
 const host=useRef<HTMLDivElement>(null);
 const editor=useRef<Monaco.editor.IStandaloneCodeEditor|null>(null);
 const monacoRef=useRef<MonacoApi|null>(null);
 const shown=useRef("");
 const cursorRef=useRef(onCursor);cursorRef.current=onCursor;
 const [ready,setReady]=useState(false),[failed,setFailed]=useState("");
 useEffect(()=>{
  let disposed=false;
  loadMonaco().then(monaco=>{
   if(disposed||!host.current)return;
   monacoRef.current=monaco;
   const instance=monaco.editor.create(host.current,{
    readOnly:true,domReadOnly:true,readOnlyMessage,automaticLayout:true,theme:"antra-dark",
    fontFamily:font,fontSize:12,lineHeight:18,minimap:{enabled:true,renderCharacters:false,maxColumn:80},
    scrollBeyondLastLine:false,renderLineHighlight:"all",stickyScroll:{enabled:true},folding:true,showFoldingControls:"mouseover",
    wordWrap:wordWrap?"on":"off",smoothScrolling:false,fixedOverflowWidgets:true,contextmenu:true,links:false,
    padding:{top:6},scrollbar:{verticalScrollbarSize:10,horizontalScrollbarSize:10},
   });
   instance.onDidChangeCursorSelection(()=>{
    const position=instance.getPosition(),model=instance.getModel(),selection=instance.getSelection();
    if(position&&model&&selection)cursorRef.current?.({line:position.lineNumber,column:position.column,selected:model.getValueInRange(selection).length});
   });
   editor.current=instance;setReady(true);
  },error=>{if(!disposed)setFailed(message(error))});
  return()=>{
   disposed=true;
   const instance=editor.current;
   if(instance&&shown.current)views.set(shown.current,instance.saveViewState());
   instance?.dispose();editor.current=null;
  };
 },[]);
 // Swap models per tab and keep each tab's cursor, scroll and folding.
 useEffect(()=>{
  const instance=editor.current,monaco=monacoRef.current;
  if(!ready||!instance||!monaco)return;
  if(shown.current&&shown.current!==tabKey)views.set(shown.current,instance.saveViewState());
  const model=modelFor(monaco,scope,path,content);
  if(instance.getModel()!==model){
   instance.setModel(model);
   const view=views.get(tabKey) as Monaco.editor.ICodeEditorViewState|undefined;
   if(view)instance.restoreViewState(view);else instance.setScrollTop(0);
  }
  shown.current=tabKey;
 },[ready,scope,tabKey,path,content]);
 useEffect(()=>{editor.current?.updateOptions({wordWrap:wordWrap?"on":"off"})},[wordWrap,ready]);
 useImperativeHandle(ref,()=>({
  find:()=>{const e=editor.current;if(!e)return;e.focus();void e.getAction("actions.find")?.run()},
  gotoLine:()=>{const e=editor.current;if(!e)return;e.focus();void e.getAction("editor.action.gotoLine")?.run()},
  focus:()=>editor.current?.focus(),
  copy:async()=>{
   const e=editor.current,model=e?.getModel(),selection=e?.getSelection();
   const selected=model&&selection&&!selection.isEmpty()?model.getValueInRange(selection):"";
   await navigator.clipboard.writeText(selected||content);
   return selected?"selection":"file";
  },
 }),[content]);
 if(failed)return <div className="ws-editor-fallback"><p className="ws-notice" role="status">The code editor could not load ({failed}). Showing plain text.</p><PlainCode content={content}/></div>;
 return <div className="ws-monaco" ref={host} data-language={languageOf(path)} aria-label={"Code editor: "+path}/>;
});

export function DiffViewer({scope,path,original,modified,inline}:{scope:string;path:string;original:string;modified:string;inline:boolean}){
 const host=useRef<HTMLDivElement>(null);
 const diff=useRef<Monaco.editor.IStandaloneDiffEditor|null>(null);
 const [failed,setFailed]=useState(""),[ready,setReady]=useState(false);
 useEffect(()=>{
  let disposed=false;
  loadMonaco().then(monaco=>{
   if(disposed||!host.current)return;
   diff.current=monaco.editor.createDiffEditor(host.current,{
    readOnly:true,originalEditable:false,domReadOnly:true,readOnlyMessage,automaticLayout:true,theme:"antra-dark",
    fontFamily:font,fontSize:12,lineHeight:18,renderSideBySide:!inline,useInlineViewWhenSpaceIsLimited:true,
    ignoreTrimWhitespace:false,renderOverviewRuler:true,hideUnchangedRegions:{enabled:true},minimap:{enabled:false},scrollBeyondLastLine:false,
   });
   setReady(true);
  },error=>{if(!disposed)setFailed(message(error))});
  return()=>{disposed=true;const d=diff.current;const models=d?.getModel();d?.dispose();models?.original.dispose();models?.modified.dispose();diff.current=null};
 },[]);
 useEffect(()=>{
  const d=diff.current;
  if(!ready||!d)return;
  void loadMonaco().then(monaco=>{
   const before=d.getModel(),language=languageOf(path);
   d.setModel({original:monaco.editor.createModel(original,language),modified:monaco.editor.createModel(modified,language)});
   before?.original.dispose();before?.modified.dispose();
  });
 },[ready,scope,path,original,modified]);
 useEffect(()=>{diff.current?.updateOptions({renderSideBySide:!inline})},[inline,ready]);
 if(failed)return <div className="ws-editor-fallback"><p className="ws-notice" role="status">The diff viewer could not load ({failed}).</p><PlainCode content={modified}/></div>;
 return <div className="ws-monaco ws-diff" ref={host} aria-label={"Changes in "+path}/>;
}

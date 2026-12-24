// Test double for src/daily/monaco-setup.ts. jsdom cannot run the real
// editor (no layout, no workers), so this renders the model text as lines and
// records the calls the Workspace makes. Not part of the product.
const models=new Map();
const key=(uri)=>uri.toString();
class Uri{constructor(parts){Object.assign(this,parts)}toString(){return `${this.scheme}://${this.authority??""}${this.path??""}`}static from(parts){return new Uri(parts)}}
class Model{
 constructor(value,language,uri){this.value=value;this.language=language;this.uri=uri;this.disposed=false;this.listeners=[]}
 getValue(){return this.value}
 setValue(v){this.value=v;for(const l of this.listeners)l()}
 getValueInRange(){return ""}
 getLanguageId(){return this.language}
 dispose(){this.disposed=true;if(this.uri)models.delete(key(this.uri))}
}
function paint(host,text,cls){
 host.replaceChildren();
 const doc=host.ownerDocument;
 for(const [i,line] of text.split("\n").entries()){const row=doc.createElement("div");row.className="ws-code-line "+(cls??"");row.textContent=line;row.dataset.line=String(i+1);host.appendChild(row)}
}
export const calls=globalThis.__monacoCalls=[];
function editor(host,options){
 let model=null,scrollTop=0,cursor={lineNumber:1,column:1};
 const opts={...options};
 host.dataset.readOnly=String(!!options.readOnly);
 const api={
  options:opts,
  getModel:()=>model,
  setModel(m){model=m;paint(host,m?.getValue()??"");host.dataset.model=m?.uri?key(m.uri):""},
  saveViewState:()=>({scrollTop,cursor:{...cursor}}),
  restoreViewState(v){scrollTop=v.scrollTop;cursor=v.cursor;host.dataset.scrollTop=String(scrollTop)},
  setScrollTop(v){scrollTop=v;host.dataset.scrollTop=String(v)},
  getPosition:()=>cursor,
  getSelection:()=>({isEmpty:()=>true}),
  onDidChangeCursorSelection(){return {dispose(){}}},
  updateOptions(o){Object.assign(opts,o);if(o.wordWrap)host.dataset.wordWrap=o.wordWrap},
  getAction:(id)=>({run:async()=>{calls.push(id);host.dataset.lastAction=id}}),
  focus(){},
  dispose(){host.replaceChildren();host.dataset.disposed="true"},
  // Test hook: move the cursor and scroll as a reader would.
  __scroll(top,line){scrollTop=top;cursor={lineNumber:line,column:1}},
 };
 host.__editor=api;
 if(options.wordWrap)host.dataset.wordWrap=options.wordWrap;
 return api;
}
export const monaco={
 Uri,
 editor:{
  getModel:(uri)=>models.get(key(uri))??null,
  createModel(value,language,uri){const m=new Model(value,language,uri);if(uri)models.set(key(uri),m);return m},
  create:(host,options)=>editor(host,options),
  createDiffEditor(host,options){
   let pair=null;const opts={...options};
   host.dataset.sideBySide=String(options.renderSideBySide);
   return {
    getModel:()=>pair,
    setModel(p){pair=p;host.replaceChildren();const doc=host.ownerDocument;
     const a=doc.createElement("div");a.className="mock-diff-original";paint(a,p.original.getValue(),"removed");
     const b=doc.createElement("div");b.className="mock-diff-modified";paint(b,p.modified.getValue(),"added");host.append(a,b)},
    updateOptions(o){Object.assign(opts,o);if("renderSideBySide" in o)host.dataset.sideBySide=String(o.renderSideBySide)},
    dispose(){host.replaceChildren()},
   };
  },
  defineTheme(){},setTheme(){},
 },
};

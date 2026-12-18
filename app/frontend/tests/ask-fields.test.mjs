import assert from "node:assert/strict";
import {mkdtemp,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";

// A small stand-in for the DOM: enough for askFields to build its form.
function fakeDocument(){
 const listeners=[];
 const element=tag=>{
  const node={tag,children:[],attributes:{},handlers:{},value:"",textContent:"",className:"",parent:null,focused:false,
   append(...kids){for(const kid of kids){kid.parent=this;this.children.push(kid);}},
   setAttribute(name,value){this.attributes[name]=value;},
   addEventListener(type,fn){this.handlers[type]=fn;},
   remove(){if(this.parent)this.parent.children=this.parent.children.filter(kid=>kid!==this);this.parent=null;},
   focus(){this.focused=true;}};
  return node;
 };
 const body=element("body");
 return {body,listeners,createElement:element,
  addEventListener(type,fn){listeners.push(fn);},removeEventListener(type,fn){listeners.splice(listeners.indexOf(fn),1);},
  key(key,target){const event={key,target,defaultPrevented:false,preventDefault(){this.defaultPrevented=true},stopPropagation(){}};for(const fn of [...listeners])fn(event);}};
}
const find=(node,tag)=>node.tag===tag?[node]:node.children.flatMap(kid=>find(kid,tag));
const button=(doc,text)=>find(doc.body,"button").find(b=>b.textContent===text);

const root=join(dirname(fileURLToPath(import.meta.url)),"..");
const dir=await mkdtemp(join(tmpdir(),"ask-fields-"));
try{
 const outfile=join(dir,"ask-fields.mjs");
 await build({entryPoints:[join(root,"src/services/ask-fields.ts")],bundle:true,platform:"node",format:"esm",outfile,logLevel:"error"});
 const {askFields}=await import(pathToFileURL(outfile).href);

 // QA-012: the fields are shown in the page and Save returns what was typed.
 let doc=fakeDocument();
 let answer=askFields("Environment",[{label:"Name",value:"staging"},{label:"Access",value:"Read-only",options:["Disabled","Read-only","Read / Write"]}],doc);
 const inputs=[...find(doc.body,"input"),...find(doc.body,"select")];
 assert.equal(inputs.length,2);
 assert.equal(inputs[0].value,"staging");
 assert.equal(inputs[0].focused,true,"the first field takes the focus");
 assert.equal(inputs[1].value,"Read-only");
 inputs[0].value="prod";
 button(doc,"Save").handlers.click();
 assert.deepEqual(await answer,["prod","Read-only"]);
 assert.equal(doc.body.children.length,0,"the dialog is removed");
 assert.equal(doc.listeners.length,0,"the key listener is removed");

 // Cancel and Escape give null; Enter in a field saves.
 doc=fakeDocument();
 answer=askFields("Prefix",[{label:"Prefix",value:"AEP"}],doc);
 button(doc,"Cancel").handlers.click();
 assert.equal(await answer,null);
 doc=fakeDocument();
 answer=askFields("Prefix",[{label:"Prefix",value:"AEP"}],doc);
 doc.key("Escape",doc.body);
 assert.equal(await answer,null);
 doc=fakeDocument();
 answer=askFields("Prefix",[{label:"Prefix",value:"AEP"}],doc);
 doc.key("Enter",find(doc.body,"input")[0]);
 assert.deepEqual(await answer,["AEP"]);

 // An unknown current value falls back to the first option.
 doc=fakeDocument();
 answer=askFields("Access",[{label:"Access",value:"Root",options:["Disabled","Read-only"]}],doc);
 assert.equal(find(doc.body,"select")[0].value,"Disabled");
 button(doc,"Cancel").handlers.click();
 await answer;
}finally{await rm(dir,{recursive:true,force:true});}

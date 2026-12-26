// jsdom cannot render a canvas-backed terminal. Mock only the terminal
// renderer; workspace UI, keyboard handlers, and Wails bridge stay real.
export class Terminal {
 cols=80; rows=24;
 loadAddon(){}
 open(host){
  this.host=host;this.input=host.ownerDocument.createElement("textarea");
  this.input.setAttribute("aria-label","Mock terminal input");
  this.input.addEventListener("input",()=>this.listener?.(this.input.value));
  this.out=host.ownerDocument.createElement("pre");
  host.append(this.input,this.out);
 }
 onData(listener){this.listener=listener;return {dispose:()=>{this.listener=undefined}}}
 write(data){this.out.textContent+=typeof data==="string"?data:new TextDecoder().decode(data)}
 focus(){this.input?.focus()}
 clear(){if(this.out)this.out.textContent="";this.cleared=(this.cleared??0)+1}
 dispose(){this.host?.replaceChildren()}
}
export class FitAddon {fit(){}}

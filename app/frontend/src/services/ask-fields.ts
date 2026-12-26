// The macOS WebView in Wails v2 has no prompt panel: window.prompt returns
// null at once, so a field asked that way could never be filled in. askFields
// shows the fields in an in-page dialog instead.

export interface AskField{label:string;value?:string;options?:string[]}

/** Shows a form with the fields; the values in order, or null on Cancel or Escape. */
export function askFields(title:string,fields:AskField[],doc:Document=document):Promise<string[]|null>{
 return new Promise(resolve=>{
  const overlay=doc.createElement("div");overlay.className="overlay";
  const dialog=doc.createElement("div");dialog.className="dialog";dialog.setAttribute("role","dialog");dialog.setAttribute("aria-modal","true");
  const heading=doc.createElement("h2");heading.textContent=title;dialog.append(heading);
  const inputs=fields.map((field,index)=>{
   const label=doc.createElement("label");label.textContent=field.label;label.htmlFor="ask-field-"+index;
   let input:HTMLInputElement|HTMLSelectElement;
   if(field.options){
    const select=doc.createElement("select");
    for(const value of field.options){const option=doc.createElement("option");option.value=value;option.textContent=value;select.append(option);}
    select.value=field.value&&field.options.includes(field.value)?field.value:field.options[0]??"";
    input=select;
   }else{const text=doc.createElement("input");text.value=field.value??"";input=text;}
   input.id="ask-field-"+index;dialog.append(label,input);return input;
  });
  const row=doc.createElement("div");row.className="right space";
  const cancel=doc.createElement("button");cancel.textContent="Cancel";
  const save=doc.createElement("button");save.className="primary";save.textContent="Save";
  row.append(cancel,save);dialog.append(row);overlay.append(dialog);
  const finish=(values:string[]|null)=>{doc.removeEventListener("keydown",key,true);overlay.remove();resolve(values);};
  const key=(event:KeyboardEvent)=>{
   if(event.key==="Escape"){event.preventDefault();event.stopPropagation();finish(null);}
   else if(event.key==="Enter"&&inputs.includes(event.target as HTMLInputElement)){event.preventDefault();event.stopPropagation();finish(inputs.map(input=>input.value));}
  };
  cancel.addEventListener("click",()=>finish(null));
  save.addEventListener("click",()=>finish(inputs.map(input=>input.value)));
  doc.addEventListener("keydown",key,true);
  doc.body.append(overlay);
  inputs[0]?.focus();
 });
}

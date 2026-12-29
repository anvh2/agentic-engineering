import {highlightCode,knownLanguage} from "./code-highlight";

const escapes:Record<string,string>={"&":"&amp;","<":"&lt;",">":"&gt;",'"':"&quot;","'":"&#39;"};
const escape=(text:string)=>text.replace(/[&<>"']/g,c=>escapes[c]);

export function safeLink(raw:string):string|undefined{
 try{
  const url=new URL(raw);
  return url.protocol==="https:"||url.protocol==="http:"?url.href:undefined;
 }catch{
  return undefined;
 }
}

const open="",close="";
const forged=new RegExp("["+open+close+"]","g");

function inline(source:string):string{
 const held:string[]=[];
 const hold=(html:string)=>open+(held.push(html)-1)+close;
 let text=source.replace(forged,"");
 text=text.replace(/`([^`\n]+)`/g,(_,code:string)=>hold("<code>"+escape(code)+"</code>"));
 text=text.replace(/\[([^\]\n]+)\]\(([^)\s]+)\)/g,(whole:string,label:string,target:string)=>{
  const href=safeLink(target);
  return href?hold('<a href="'+escape(href)+'" data-external-link rel="noopener noreferrer">'+emphasis(escape(label))+'</a>'):whole;
 });
 text=emphasis(escape(text));
 const marker=new RegExp(open+"(\\d+)"+close,"g");
 const restore=(html:string):string=>html.replace(marker,(_,i:string)=>restore(held[Number(i)]??""));
 return restore(text);
}

function emphasis(escaped:string):string{
 return escaped
  .replace(/\*\*([^*\n]+?)\*\*/g,"<strong>$1</strong>")
  .replace(/(^|[^*\w])\*(?!\s)([^*\n]+?)(?<!\s)\*(?![*\w])/g,"$1<em>$2</em>")
  .replace(/(^|[^_\w])_(?!\s)([^_\n]+?)(?<!\s)_(?![_\w])/g,"$1<em>$2</em>");
}

const bullet=/^\s*[-*+]\s+(.*)$/;
const numbered=/^\s*\d+[.)]\s+(.*)$/;
const heading=/^(#{1,6})\s+(.*)$/;
const quote=/^>\s?(.*)$/;


function tableCells(line:string):string[]{
 const cells=line.trim().replace(/^\|/,"").replace(/(?<!\\)\|$/,"").split(/(?<!\\)\|/);
 return cells.map(cell=>cell.trim().replace(/\\\|/g,"|"));
}
function tableStart(lines:string[],i:number):boolean{
 if(!lines[i]?.includes("|")||!lines[i+1]?.includes("|"))return false;
 const headers=tableCells(lines[i]), separators=tableCells(lines[i+1]);
 return headers.length>0&&headers.length===separators.length&&separators.every(cell=>/^:?-{3,}:?$/.test(cell));
}

// A fenced block keeps its source as text: the Copy button copies the code
// element's text, which the highlighter never changes.
export function codeBlock(code:string,lang:string):string{
 const label=lang?escape(lang):"Code";
 return '<div class="md-code"><div class="md-code-bar"><span>'+label+'</span><button type="button" class="md-code-copy" data-copy-code aria-label="Copy code" title="Copy code">Copy</button></div><pre><code'+(knownLanguage(lang)?' data-lang="'+escape(lang.toLowerCase())+'"':"")+'>'+highlightCode(code,lang)+"</code></pre></div>";
}

interface ListItem {indent:number;ordered:boolean;text:string}

// nestedList nests list items by their indentation: a deeper item opens a
// list inside the item before it. Bullets and numbers can mix by level.
function nestedList(items:ListItem[]):string{
 const open:{indent:number;tag:string}[]=[];
 let html="";
 for(const item of items){
  const tag=item.ordered?"ol":"ul";
  while(open.length&&item.indent<open[open.length-1].indent)html+="</li></"+open.pop()!.tag+">";
  const top=open[open.length-1];
  if(top&&item.indent===top.indent&&top.tag===tag)html+="</li>";
  else{
   if(top&&item.indent===top.indent)html+="</li></"+open.pop()!.tag+">";
   html+="<"+tag+">";open.push({indent:item.indent,tag});
  }
  html+="<li>"+inline(item.text);
 }
 while(open.length)html+="</li></"+open.pop()!.tag+">";
 return html;
}

/** Document mode renders headings as a heading hierarchy and --- as a rule;
 * chat keeps headings as bold lines so replies stay compact. */
export interface MarkdownOptions {document?:boolean}

export function renderMarkdown(body:string,options:MarkdownOptions={}):string{
 const lines=body.replace(/\r\n?/g,"\n").split("\n");
 const out:string[]=[];
 let i=0;
 while(i<lines.length){
  const line=lines[i];
  if(!line.trim()){i++;continue;}
  if(/^```/.test(line.trim())){
   const lang=/^```\s*([\w+#.-]{1,24})/.exec(line.trim())?.[1]??"";
   const code:string[]=[];
   for(i++;i<lines.length&&!/^```\s*$/.test(lines[i].trim());i++)code.push(lines[i]);
   i++;
   out.push(codeBlock(code.join("\n"),lang));
   continue;
  }
  if(tableStart(lines,i)){
   const headers=tableCells(line);
   i+=2;
   const rows:string[]=[];
   for(;i<lines.length&&lines[i].trim()&&lines[i].includes("|")&&!tableStart(lines,i)&&!heading.test(lines[i])&&!/^\s*```/.test(lines[i]);i++){
    const cells=tableCells(lines[i]);
    rows.push("<tr>"+headers.map((_,j)=>"<td>"+inline(cells[j]??"")+"</td>").join("")+"</tr>");
   }
   out.push("<table><thead><tr>"+headers.map(cell=>"<th>"+inline(cell)+"</th>").join("")+"</tr></thead><tbody>"+rows.join("")+"</tbody></table>");
   continue;
  }
  const head=heading.exec(line);
  if(head){
   const level=head[1].length;
   out.push(options.document?"<h"+level+' class="md-h'+level+'">'+inline(head[2])+"</h"+level+">":'<p class="md-heading"><strong>'+inline(head[2])+"</strong></p>");
   i++;continue;
  }
  if(options.document&&/^\s*([-*_])(\s*\1){2,}\s*$/.test(line)){out.push("<hr>");i++;continue;}
  if(options.document&&(bullet.test(line)||numbered.test(line))){
   const items:ListItem[]=[];
   for(;i<lines.length&&(bullet.test(lines[i])||numbered.test(lines[i]));i++){
    const ordered=!bullet.test(lines[i]);
    items.push({indent:/^\s*/.exec(lines[i])![0].replace(/\t/g,"    ").length,ordered,text:(ordered?numbered:bullet).exec(lines[i])![1]});
   }
   out.push(nestedList(items));
   continue;
  }
  const list=bullet.test(line)?bullet:numbered.test(line)?numbered:undefined;
  if(list){
   const items:string[]=[];
   for(;i<lines.length&&list.test(lines[i]);i++)items.push("<li>"+inline(list.exec(lines[i])![1])+"</li>");
   const tag=list===bullet?"ul":"ol";
   out.push("<"+tag+">"+items.join("")+"</"+tag+">");
   continue;
  }
  if(quote.test(line)){
   const quoted:string[]=[];
   for(;i<lines.length&&quote.test(lines[i]);i++)quoted.push(inline(quote.exec(lines[i])![1]));
   out.push("<blockquote>"+quoted.join("<br>")+"</blockquote>");
   continue;
  }
  const paragraph:string[]=[];
  for(;i<lines.length&&lines[i].trim()&&!/^```/.test(lines[i].trim())&&!heading.test(lines[i])&&!bullet.test(lines[i])&&!numbered.test(lines[i])&&!quote.test(lines[i])&&!tableStart(lines,i);i++)paragraph.push(inline(lines[i]));
  out.push("<p>"+paragraph.join("<br>")+"</p>");
 }
 return out.join("");
}

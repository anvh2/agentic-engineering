// A small, safe Markdown renderer for issue conversation messages.
//
// Safety comes from the order of work, not from filtering afterwards: all text
// is HTML-escaped before any markup is added, and the only markup produced is a
// fixed set of tags without author-controlled attributes. A link keeps its
// target only when it parses as http or https; its text is escaped like any
// other. Raw HTML, images and every other URL scheme come out as plain text.
// Supported: paragraphs, line breaks, headings, bold, italic, inline code,
// fenced code, bulleted and numbered lists, quotes, links and pipe tables.

const escapes:Record<string,string>={"&":"&amp;","<":"&lt;",">":"&gt;",'"':"&quot;","'":"&#39;"};
const escape=(text:string)=>text.replace(/[&<>"']/g,c=>escapes[c]);

/** The only URLs a message may link to. */
export function safeLink(raw:string):string|undefined{
 try{
  const url=new URL(raw);
  return url.protocol==="https:"||url.protocol==="http:"?url.href:undefined;
 }catch{
  return undefined;
 }
}

// Placeholders mark finished markup while the rest of a line is processed. The
// private-use characters are removed from input first, so a message cannot
// forge one.
const open="",close="";
const forged=new RegExp("["+open+close+"]","g");

function inline(source:string):string{
 const held:string[]=[];
 const hold=(html:string)=>open+(held.push(html)-1)+close;
 let text=source.replace(forged,"");
 // Code first, so nothing inside it is read as markup.
 text=text.replace(/`([^`\n]+)`/g,(_,code:string)=>hold("<code>"+escape(code)+"</code>"));
 text=text.replace(/\[([^\]\n]+)\]\(([^)\s]+)\)/g,(whole:string,label:string,target:string)=>{
  const href=safeLink(target);
  return href?hold('<a href="'+escape(href)+'" data-external-link rel="noopener noreferrer">'+emphasis(escape(label))+'</a>'):whole;
 });
 text=emphasis(escape(text));
 // A held fragment may hold earlier ones, such as code inside a link label.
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


// Pipe tables: escaped pipes stay inside cells; all cell content uses the safe inline renderer.
function tableCells(line:string):string[]{
 const cells=line.trim().replace(/^\|/,"").replace(/(?<!\\)\|$/,"").split(/(?<!\\)\|/);
 return cells.map(cell=>cell.trim().replace(/\\\|/g,"|"));
}
function tableStart(lines:string[],i:number):boolean{
 if(!lines[i]?.includes("|")||!lines[i+1]?.includes("|"))return false;
 const headers=tableCells(lines[i]), separators=tableCells(lines[i+1]);
 return headers.length>0&&headers.length===separators.length&&separators.every(cell=>/^:?-{3,}:?$/.test(cell));
}

/** Renders a message body to HTML that is safe to insert as markup. */
export function renderMarkdown(body:string):string{
 const lines=body.replace(/\r\n?/g,"\n").split("\n");
 const out:string[]=[];
 let i=0;
 while(i<lines.length){
  const line=lines[i];
  if(!line.trim()){i++;continue;}
  if(/^```/.test(line.trim())){
   const code:string[]=[];
   for(i++;i<lines.length&&!/^```\s*$/.test(lines[i].trim());i++)code.push(lines[i]);
   i++;
   out.push("<pre><code>"+escape(code.join("\n"))+"</code></pre>");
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
  if(head){out.push('<p class="md-heading"><strong>'+inline(head[2])+"</strong></p>");i++;continue;}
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

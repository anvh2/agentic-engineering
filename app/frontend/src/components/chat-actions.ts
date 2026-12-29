// Reading aids for the chat timeline: copy a code block or a message, and
// jump back to the latest message after scrolling up to read. None of them
// sends anything to an agent or changes the conversation.

// The transcript follows new output only while the reader is this close to
// the bottom; further up, it stays where they are reading.
export const followDistance=80;

const blockEnds="p,pre,blockquote,ul,ol,table,.md-code,.md-heading,.group-body";
const lineEnds="li,tr";

// The readable text of a message: its text blocks with their line breaks,
// without tool calls, permission or decision cards, or the code-block bar.
export function messageText(article:Element):string{
 // A command's reply sits inside its collapsible output card.
 const body=article.querySelector(".group-message-content > header + div, .group-message-content > header + details.chat-command-output > div");
 if(!body)return "";
 const copy=body.cloneNode(true) as Element;
 copy.querySelectorAll("details,section,button,.md-code-bar").forEach(e=>e.remove());
 const doc=copy.ownerDocument;
 copy.querySelectorAll("br").forEach(e=>e.replaceWith(doc.createTextNode("\n")));
 copy.querySelectorAll(lineEnds).forEach(e=>e.append(doc.createTextNode("\n")));
 copy.querySelectorAll(blockEnds).forEach(e=>e.append(doc.createTextNode("\n\n")));
 copy.querySelectorAll("td,th").forEach(e=>e.append(doc.createTextNode("\t")));
 return (copy.textContent??"").replace(/[ \t]+\n/g,"\n").replace(/\n{3,}/g,"\n\n").trim();
}

function confirmCopied(button:HTMLButtonElement,ok:boolean){
 const label=button.getAttribute("aria-label")||"",text=button.textContent||"";
 const shown=ok?"Copied":"Copy failed";
 button.setAttribute("aria-label",shown);
 button.title=shown;
 button.dataset.copied=ok?"true":"false";
 // A labelled button shows the outcome in its label; an icon-only one in
 // its tooltip and colour.
 const caption=button.classList.contains("md-code-copy")?button:button.querySelector("span");
 const before=caption?.textContent??text;
 if(caption)caption.textContent=shown;
 setTimeout(()=>{button.setAttribute("aria-label",label);button.title=label;delete button.dataset.copied;if(caption)caption.textContent=before;},1500);
}

async function copy(button:HTMLButtonElement,text:string){
 try{await navigator.clipboard.writeText(text);confirmCopied(button,true);}
 catch{confirmCopied(button,false);}
}

export function syncJumpToLatest(scope:ParentNode){
 const transcript=scope instanceof Element&&scope.matches(".chat-transcript")?scope:scope.querySelector<HTMLElement>(".chat-transcript");
 const jump=transcript?.parentElement?.querySelector<HTMLButtonElement>("[data-chat-jump]");
 if(!transcript||!jump)return;
 jump.hidden=transcript.scrollHeight-transcript.scrollTop-transcript.clientHeight<=followDistance;
}

export function installChatActions(root:HTMLElement){
 root.addEventListener("click",event=>{
  const target=event.target instanceof Element?event.target:null;
  const button=target?.closest<HTMLButtonElement>("[data-copy-code],[data-copy-message],[data-chat-jump]");
  if(!button)return;
  if(button.hasAttribute("data-copy-code")){
   void copy(button,button.closest(".md-code")?.querySelector("code")?.textContent??"");
  }else if(button.hasAttribute("data-copy-message")){
   const article=button.closest(".group-message");
   if(article)void copy(button,messageText(article));
  }else{
   const transcript=button.parentElement?.querySelector<HTMLElement>(".chat-transcript");
   if(transcript){transcript.scrollTop=transcript.scrollHeight;button.hidden=true;}
  }
 });
 // Scroll events do not bubble; capture sees every transcript's.
 root.addEventListener("scroll",event=>{
  if(event.target instanceof Element&&event.target.matches(".chat-transcript"))syncJumpToLatest(event.target);
 },true);
}

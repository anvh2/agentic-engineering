import {Braces,Database,File,FileCode2,FileCog,FileImage,FileTerminal,FileText,Folder,FolderOpen,Lock} from "lucide-react";

// File-type presentation for the Workspace: icon, tone and Monaco language.
const languages:Record<string,string>={
 go:"go",ts:"typescript",tsx:"typescript",mts:"typescript",cts:"typescript",js:"javascript",jsx:"javascript",mjs:"javascript",cjs:"javascript",
 json:"json",jsonc:"json",yaml:"yaml",yml:"yaml",md:"markdown",markdown:"markdown",sql:"sql",sh:"shell",bash:"shell",zsh:"shell",
 py:"python",css:"css",scss:"scss",html:"html",htm:"html",xml:"xml",svg:"xml",plist:"xml",toml:"ini",ini:"ini",cfg:"ini",conf:"ini",
 rs:"rust",java:"java",kt:"kotlin",kts:"kotlin",swift:"swift",rb:"ruby",php:"php",c:"cpp",h:"cpp",cc:"cpp",cpp:"cpp",hpp:"cpp",
 cs:"csharp",proto:"protobuf",graphql:"graphql",gql:"graphql",tf:"hcl",hcl:"hcl",lua:"lua",
};
const names:Record<string,string>={dockerfile:"dockerfile",makefile:"plaintext","go.mod":"plaintext","go.sum":"plaintext"};

export const extension=(path:string)=>{const name=path.slice(path.lastIndexOf("/")+1).toLowerCase();const dot=name.lastIndexOf(".");return dot>0?name.slice(dot+1):""};
export function languageOf(path:string):string{
 const name=path.slice(path.lastIndexOf("/")+1).toLowerCase();
 return names[name]??(name.startsWith("dockerfile")?"dockerfile":languages[extension(path)]??"plaintext");
}
export const languageLabel=(id:string)=>({plaintext:"Plain text",typescript:"TypeScript",javascript:"JavaScript",json:"JSON",yaml:"YAML",go:"Go",sql:"SQL",markdown:"Markdown",shell:"Shell",csharp:"C#",cpp:"C/C++",hcl:"HCL",ini:"INI / TOML"} as Record<string,string>)[id]??id[0].toUpperCase()+id.slice(1);

export function FileIcon({path,directory=false,open=false,size=14}:{path:string;directory?:boolean;open?:boolean;size?:number}){
 if(directory)return open?<FolderOpen size={size} className="ws-icon folder"/>:<Folder size={size} className="ws-icon folder"/>;
 const ext=extension(path),lang=languageOf(path),name=path.slice(path.lastIndexOf("/")+1).toLowerCase();
 if(ext==="json"||ext==="jsonc")return <Braces size={size} className="ws-icon json"/>;
 if(ext==="sum"||name.endsWith(".lock")||name==="package-lock.json")return <Lock size={size} className="ws-icon muted"/>;
 if(["png","jpg","jpeg","gif","webp","ico","icns"].includes(ext))return <FileImage size={size} className="ws-icon muted"/>;
 if(lang==="sql")return <Database size={size} className="ws-icon data"/>;
 if(lang==="shell")return <FileTerminal size={size} className="ws-icon muted"/>;
 if(lang==="markdown"||ext==="txt")return <FileText size={size} className="ws-icon doc"/>;
 if(lang==="yaml"||lang==="ini"||lang==="dockerfile"||name.startsWith(".")||name==="makefile"||name==="go.mod")return <FileCog size={size} className="ws-icon config"/>;
 if(lang!=="plaintext")return <FileCode2 size={size} className={"ws-icon code lang-"+lang}/>;
 return <File size={size} className="ws-icon muted"/>;
}

export const sizeLabel=(size:number)=>size<1024?size+" B":size<1024*1024?(size/1024).toFixed(1)+" KB":(size/(1024*1024)).toFixed(1)+" MB";
export const statusLetter=(status:string)=>({MODIFIED:"M",ADDED:"A",DELETED:"D",RENAMED:"R",COPIED:"C",UNTRACKED:"U",CONFLICTED:"!",TYPE_CHANGED:"T"} as Record<string,string>)[status]??"?";
export const statusLabel=(status:string)=>status.charAt(0)+status.slice(1).toLowerCase().replace(/_/g," ");

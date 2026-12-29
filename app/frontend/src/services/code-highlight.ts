// Lightweight syntax colouring for code blocks in chat and Markdown previews.
// It only wraps tokens of the escaped source in spans: it never changes the
// text, so copying a block returns exactly what the agent wrote.

const escapes:Record<string,string>={"&":"&amp;","<":"&lt;",">":"&gt;",'"':"&quot;","'":"&#39;"};
const escape=(text:string)=>text.replace(/[&<>"']/g,c=>escapes[c]);

type Family="c"|"hash"|"sql"|"json";

const words=(list:string)=>new Set(list.split(" "));
const keywords:Record<string,Set<string>>={
 go:words("break case chan const continue default defer else fallthrough for func go goto if import interface map package range return select struct switch type var any error string bool byte rune int int8 int16 int32 int64 uint uint8 uint16 uint32 uint64 float32 float64 nil true false iota make new len cap append panic recover"),
 ts:words("abstract any as async await boolean break case catch class const constructor continue debugger declare default delete do else enum export extends false finally for from function get if implements import in instanceof interface keyof let module namespace never new null number object of private protected public readonly return set static string super switch this throw true try type typeof undefined unknown var void while with yield"),
 rust:words("as async await break const continue crate dyn else enum extern false fn for if impl in let loop match mod move mut pub ref return self Self static struct super trait true type unsafe use where while Some None Ok Err"),
 c:words("auto bool break case catch char class const continue default delete do double else enum extern false final float for fun if import in int interface let long namespace new null nullptr override package private protected public return short static struct super switch this throw true try typedef val var void volatile when while"),
 python:words("and as assert async await break class continue def del elif else except False finally for from global if import in is lambda None nonlocal not or pass raise return True try while with yield self"),
 shell:words("if then else elif fi for while until do done case esac in function return local export readonly set unset echo cd exit source true false"),
 yaml:words("true false null yes no on off"),
 sql:words("select from where and or not insert into values update set delete create table index view drop alter add join left right inner outer on group by order having limit offset as distinct union all null is in exists between like case when then else end primary key foreign references default unique begin commit rollback"),
};

const languages:Record<string,{family:Family;keywords:string}>={
 go:{family:"c",keywords:"go"},golang:{family:"c",keywords:"go"},
 ts:{family:"c",keywords:"ts"},tsx:{family:"c",keywords:"ts"},typescript:{family:"c",keywords:"ts"},js:{family:"c",keywords:"ts"},jsx:{family:"c",keywords:"ts"},javascript:{family:"c",keywords:"ts"},mjs:{family:"c",keywords:"ts"},
 rust:{family:"c",keywords:"rust"},rs:{family:"c",keywords:"rust"},
 c:{family:"c",keywords:"c"},cpp:{family:"c",keywords:"c"},"c++":{family:"c",keywords:"c"},java:{family:"c",keywords:"c"},kotlin:{family:"c",keywords:"c"},swift:{family:"c",keywords:"c"},cs:{family:"c",keywords:"c"},csharp:{family:"c",keywords:"c"},
 python:{family:"hash",keywords:"python"},py:{family:"hash",keywords:"python"},
 sh:{family:"hash",keywords:"shell"},bash:{family:"hash",keywords:"shell"},zsh:{family:"hash",keywords:"shell"},shell:{family:"hash",keywords:"shell"},console:{family:"hash",keywords:"shell"},
 yaml:{family:"hash",keywords:"yaml"},yml:{family:"hash",keywords:"yaml"},toml:{family:"hash",keywords:"yaml"},dockerfile:{family:"hash",keywords:"shell"},makefile:{family:"hash",keywords:"shell"},
 sql:{family:"sql",keywords:"sql"},
 json:{family:"json",keywords:"yaml"},jsonc:{family:"c",keywords:"yaml"},
};

// Every alternative is unambiguous and an unterminated comment or string runs
// to the end of the block, so a hostile block costs one linear pass.
const strings=String.raw`"(?:[^"\\\n]|\\.)*"?|'(?:[^'\\\n]|\\.)*'?`;
const number=String.raw`\b(?:0[xX][0-9a-fA-F_]+|\d[\d_]*(?:\.\d+)?(?:[eE][+-]?\d+)?)\b`;
const word=String.raw`[A-Za-z_$][\w$]*`;
const patterns:Record<Family,RegExp>={
 c:new RegExp(String.raw`(\/\/[^\n]*|\/\*[\s\S]*?(?:\*\/|$))|(${strings}|${"`"}(?:[^${"`"}\\]|\\[\s\S])*${"`"}?)|(${number})|(${word})`,"g"),
 hash:new RegExp(String.raw`(#[^\n]*)|(${strings})|(${number})|(${word})`,"g"),
 sql:new RegExp(String.raw`(--[^\n]*|\/\*[\s\S]*?(?:\*\/|$))|(${strings})|(${number})|(${word})`,"g"),
 json:new RegExp(String.raw`()(${strings})|(-?${number})|(${word})`,"g"),
};

// Larger blocks are shown as plain text: colouring them adds little and
// would slow down a long transcript.
const limit=60_000;

// A fence label is untrusted text: "constructor" must not reach Object.prototype.
const language=(lang:string)=>Object.prototype.hasOwnProperty.call(languages,lang.toLowerCase())?languages[lang.toLowerCase()]:undefined;

export function knownLanguage(lang:string):boolean{
 return language(lang)!==undefined;
}

export function highlightCode(code:string,lang:string):string{
 const spec=language(lang);
 if(!spec||code.length>limit)return escape(code);
 const sql=spec.family==="sql",keys=keywords[spec.keywords];
 let out="",last=0;
 for(const m of code.matchAll(patterns[spec.family])){
  const at=m.index??0;
  out+=escape(code.slice(last,at));
  last=at+m[0].length;
  const [text,comment,str,num,name]=m;
  const cls=comment?"tok-comment":str?"tok-string":num?"tok-number":name&&keys.has(sql?name.toLowerCase():name)?"tok-keyword":"";
  out+=cls?'<span class="'+cls+'">'+escape(text)+"</span>":escape(text);
 }
 return out+escape(code.slice(last));
}

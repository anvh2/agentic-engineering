// Message timestamps for the issue conversation. Today's messages show the time
// alone; older ones add the date, and a message from another year adds the year.
const valid=(iso:string|undefined)=>iso&&!Number.isNaN(Date.parse(iso))?new Date(iso):undefined;

/** Short label for a message time, or an empty string when the time is unknown. */
export function messageTime(iso:string|undefined,now:Date=new Date(),timeZone?:string):string{
 const at=valid(iso);
 if(!at)return "";
 const options:Intl.DateTimeFormatOptions={timeZone};
 const day=(d:Date)=>new Intl.DateTimeFormat("en-GB",{...options,year:"numeric",month:"numeric",day:"numeric"}).format(d);
 const time=new Intl.DateTimeFormat("en-GB",{...options,hour:"2-digit",minute:"2-digit",hour12:false}).format(at);
 if(day(at)===day(now))return time;
 const sameYear=new Intl.DateTimeFormat("en-GB",{...options,year:"numeric"}).format(at)===new Intl.DateTimeFormat("en-GB",{...options,year:"numeric"}).format(now);
 const date=new Intl.DateTimeFormat("en-GB",{...options,day:"numeric",month:"short",...(sameYear?{}:{year:"numeric"})}).format(at);
 return date+", "+time;
}

/** The complete time for a tooltip. */
export function messageTimeTitle(iso:string|undefined,timeZone?:string):string{
 const at=valid(iso);
 return at?new Intl.DateTimeFormat("en-GB",{timeZone,dateStyle:"medium",timeStyle:"medium"}).format(at):"";
}

// The macOS WebView in Wails v2 shows no alert or confirm panel: window.confirm
// returns false at once and window.alert shows nothing. In the app these go to
// the native message dialog; window.* is only a fallback outside the app.
interface DialogBridge {Confirm(message:string,confirm:string):Promise<boolean>;Notify(message:string):Promise<void>}
const bridge=()=>(globalThis as unknown as {window?:{go?:{cmd?:{HarnessConsole?:Partial<DialogBridge>}}}}).window?.go?.cmd?.HarnessConsole;

/** Asks the Owner a yes/no question; true only when they choose `confirm`. */
export async function confirmAction(message:string,confirm="OK"):Promise<boolean>{
 const native=bridge();
 if(native?.Confirm){
  try{return (await native.Confirm(message,confirm))===true;}
  catch(error){console.error("Confirm",error);return false;}
 }
 return typeof window!=="undefined"&&window.confirm(message);
}

/** Shows a message the Owner has to acknowledge. */
export function notify(message:string):void{
 const native=bridge();
 if(native?.Notify){void native.Notify(message).catch(error=>{console.error("Notify",error,message);});return;}
 if(typeof window!=="undefined")window.alert(message);
}

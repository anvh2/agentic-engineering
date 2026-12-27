// The header of Working: one row with its views and the action that fits the
// view. The issue views are React and Objectives is rendered as text; both
// stand under this header, so the views look and behave the same.
export const workingViews=["List","Board","Backlog","History","Objectives"] as const;
export type WorkingView=typeof workingViews[number];
/** workingView is the view a navigation tab names, the board by default. */
export const workingView=(tab:string):WorkingView=>workingViews.find(v=>v===tab)??"Board";

export function renderWorkingHeader(view:WorkingView,canCreate:boolean):string{
 const views=workingViews.map(v=>'<button type="button" data-board-view="'+v+'" aria-pressed="'+(v===view)+'">'+v+'</button>').join("");
 const create=view==="Objectives"?'data-objective-new>New objective':'data-board-new="'+(view==="Backlog"?"BACKLOG":"TODO")+'">New issue';
 return '<header class="desk-work-head"><h1>Working</h1><div class="desk-segment" role="group" aria-label="Working views">'+views+'</div>'+
  (canCreate?'<button type="button" class="primary" '+create+'</button>':"")+'</header>';
}

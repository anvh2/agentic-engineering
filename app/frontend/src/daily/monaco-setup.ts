// Monaco Editor, bundled locally with its workers: the desktop app never
// loads editor code from a CDN. Only the editor core, its standard editing
// features and syntax highlighting are included. No language server is
// connected, so Go to Definition and Find References work only where a
// bundled language service provides them (JSON); see the Workspace notes.
import * as monaco from "monaco-editor/editor/editor.api";
import "monaco-editor/features/register.all";
import "monaco-editor/languages/definitions/go/register";
import "monaco-editor/languages/definitions/typescript/register";
import "monaco-editor/languages/definitions/javascript/register";
import "monaco-editor/languages/definitions/yaml/register";
import "monaco-editor/languages/definitions/markdown/register";
import "monaco-editor/languages/definitions/sql/register";
import "monaco-editor/languages/definitions/shell/register";
import "monaco-editor/languages/definitions/python/register";
import "monaco-editor/languages/definitions/css/register";
import "monaco-editor/languages/definitions/scss/register";
import "monaco-editor/languages/definitions/html/register";
import "monaco-editor/languages/definitions/xml/register";
import "monaco-editor/languages/definitions/dockerfile/register";
import "monaco-editor/languages/definitions/ini/register";
import "monaco-editor/languages/definitions/rust/register";
import "monaco-editor/languages/definitions/java/register";
import "monaco-editor/languages/definitions/kotlin/register";
import "monaco-editor/languages/definitions/swift/register";
import "monaco-editor/languages/definitions/ruby/register";
import "monaco-editor/languages/definitions/php/register";
import "monaco-editor/languages/definitions/cpp/register";
import "monaco-editor/languages/definitions/csharp/register";
import "monaco-editor/languages/definitions/protobuf/register";
import "monaco-editor/languages/definitions/graphql/register";
import "monaco-editor/languages/definitions/hcl/register";
import "monaco-editor/languages/definitions/lua/register";
import {jsonDefaults} from "monaco-editor/languages/features/json/register";
import EditorWorker from "monaco-editor/editor/editor.worker?worker";
import JsonWorker from "monaco-editor/language/json/json.worker?worker";

(self as unknown as {MonacoEnvironment:{getWorker(id:string,label:string):Worker}}).MonacoEnvironment={
 getWorker:(_id,label)=>label==="json"?new JsonWorker():new EditorWorker(),
};

// Colors follow the Antra shell tokens (desktop-shell.css, style.css).
monaco.editor.defineTheme("antra-dark",{
 base:"vs-dark",inherit:true,
 rules:[
  {token:"comment",foreground:"7c7c87",fontStyle:"italic"},
  {token:"keyword",foreground:"c6a4dd"},
  {token:"string",foreground:"9fcfa9"},
  {token:"number",foreground:"e4b568"},
  {token:"type",foreground:"8eb6ee"},
 ],
 colors:{
  "editor.background":"#141416","editor.foreground":"#e3e3e7",
  "editorLineNumber.foreground":"#5d5d66","editorLineNumber.activeForeground":"#b8b8c2",
  "editor.lineHighlightBackground":"#1d1d21","editor.lineHighlightBorder":"#1d1d21",
  "editor.selectionBackground":"#3c424e","editor.inactiveSelectionBackground":"#2c2f36",
  "editorCursor.foreground":"#d5d5dc","editorIndentGuide.background1":"#25252a","editorIndentGuide.activeBackground1":"#3a3a42",
  "editorWidget.background":"#202024","editorWidget.border":"#3d3d43","input.background":"#18181b","input.border":"#3d3d43",
  "editorGutter.background":"#141416","scrollbarSlider.background":"#ffffff1a","scrollbarSlider.hoverBackground":"#ffffff2a",
  "minimap.background":"#141416","editorStickyScroll.background":"#18181b","focusBorder":"#6f6f78",
  "diffEditor.insertedTextBackground":"#79b98e26","diffEditor.removedTextBackground":"#d18b8b26",
  "diffEditor.insertedLineBackground":"#79b98e14","diffEditor.removedLineBackground":"#d18b8b14",
 },
});
monaco.editor.setTheme("antra-dark");
// Files are inspected, not edited: config files such as tsconfig.json allow
// comments, and reporting them as errors would be noise.
jsonDefaults.setDiagnosticsOptions({validate:false,allowComments:true,schemas:[],enableSchemaRequest:false});

export {monaco};

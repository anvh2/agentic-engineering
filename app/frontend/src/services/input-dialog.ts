export function askText(label: string, initial = ""): Promise<string | null> {
  const dialog = document.createElement("dialog");
  dialog.className = "antra-input";
  const form = document.createElement("form");
  form.method = "dialog";
  const caption = document.createElement("label");
  caption.textContent = label;
  const input = document.createElement("input");
  input.value = initial;
  input.autofocus = true;
  caption.append(input);
  const cancel = document.createElement("button");
  cancel.type = "button";
  cancel.textContent = "Cancel";
  cancel.onclick = () => dialog.close("cancel");
  const save = document.createElement("button");
  save.className = "primary";
  save.type = "submit";
  save.value = "ok";
  save.textContent = "OK";
  form.append(caption, cancel, save);
  dialog.append(form);
  document.body.append(dialog);
  return new Promise(resolve => {
    dialog.onclose = () => {
      dialog.remove();
      resolve(dialog.returnValue === "ok" ? input.value : null);
    };
    dialog.showModal();
    input.select();
  });
}

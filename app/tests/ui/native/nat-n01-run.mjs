import { startAndWatch } from "./natrun.mjs";
export default async (ctx) => {
  await ctx.waitFor("document.body.innerText.length>50"); await ctx.sleep(2500);
  await startAndWatch(ctx, { id: "a89d92c2-5070-473c-b4c8-798f94bbc684", tag: "n01", dir: process.env.DIR, timeoutMin: 40 });
};

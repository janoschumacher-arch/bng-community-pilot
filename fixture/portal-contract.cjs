"use strict";
const {spawn} = require("node:child_process");
const path=require("node:path"),fs=require("node:fs"),assert=require("node:assert/strict");
const api=path.resolve(process.argv[2]),dir=fs.mkdtempSync(path.join(process.env.TEMP,"local-contract-"));
const env={...process.env};
Object.assign(process.env,{BNG_DB:path.join(dir,"db.sqlite"),BNG_WATCH_STATUS:path.join(dir,"missing"),BNG_HOST:"127.0.0.1",BNG_ORIGIN:"http://127.0.0.1:8787",BNG_ASSETS:path.join(dir,"assets")});
const {openStore}=require(path.join(api,"store.cjs"));
const store=openStore(process.env.BNG_DB,require(path.join(api,"league/pilot-mode.cjs")).options(process.env));
const server=require(path.join(api,"pilot.cjs")).createServer(store);
const accessCode=store.invite("LocalPilot",true);
const observed=[];
server.prependListener("request",req=>{observed.push(req.method+" "+req.url.split("?")[0]);});
server.listen(0,"127.0.0.1",async()=>{
 try{
 const port=String(server.address().port);
 for(const [endpoint,status] of [["home",401],["community",401]]){
 const r=await fetch("http://127.0.0.1:"+port+"/api/client/"+endpoint,endpoint==="home"?{}:{method:"POST",headers:{"Content-Type":"application/json"},body:'{"action":"match","id":"invalid"}'});
 console.log("anonymous",endpoint,r.status);
 assert.equal(r.status,status);
 }
 observed.length=0;
 const result=await new Promise(resolve=>spawn("go",["test","-count=1","-run","^TestPilotContract$","-v","."],{stdio:"inherit",env:{...env,BNG_CONTRACT_CODE:accessCode,BNG_COMMUNITY_PORT:port}}).once("exit",resolve));
 console.log("Route sequence",observed);
 assert.equal(result,0);
 assert.deepEqual(observed,["GET /api/health","POST /api/client/community","POST /api/token","GET /api/client/home",
   "GET /api/client/home","POST /api/client/seek/change-checked","GET /api/client/home",
   "GET /api/client/home","POST /api/client/seek/change-checked","GET /api/client/home",
   "GET /api/health","GET /api/client/home","GET /api/health"]);
 }finally{server.close(()=>store.close());}
});

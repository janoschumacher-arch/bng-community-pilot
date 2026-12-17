"use strict";
const fs=require("node:fs");
function word(n){const b=Buffer.alloc(2);b.writeUInt16LE(n);return b;}
function dword(n){const b=Buffer.alloc(4);b.writeUInt32LE(n>>>0);return b;}
function text(s){return Buffer.from(s+"\0","utf16le");}
function pad(b){return Buffer.concat([b,Buffer.alloc((-b.length)&3)]);}
function block(key,type,value,valueLength,children=[]){
 const head=pad(Buffer.concat([word(0),word(valueLength),word(type),text(key)]));
 let all=Buffer.concat([head,value]);
 for(const child of children)all=Buffer.concat([pad(all),child]);
 if(all.length>65535)throw Error("Resource too large");
 all.writeUInt16LE(all.length,0);
 return all;
}
function resource(info){
 const p=info.productVersion.split(".").map(Number);
 if(p.length!==4||p.some(n=>!Number.isInteger(n)||n<0||n>65535))throw Error("Invalid version");
 const ms=p[0]*65536+p[1],ls=p[2]*65536+p[3];
 const fixed=Buffer.concat([0xfeef04bd,0x10000,ms,ls,ms,ls,0x3f,2,0x40004,1,0,0,0].map(dword));
 const values={CompanyName:info.companyName,FileDescription:info.comments,
 FileVersion:info.productVersion,InternalName:"bng-pregame",
 OriginalFilename:"bng-pregame.exe",ProductName:info.productName,
 ProductVersion:info.productVersion};
 const strings=Object.entries(values).map(([key,value])=>{
 if(typeof value!=="string"||!value||value.includes("\0"))throw Error("Missing metadata");
 const b=text(value);return block(key,1,b,b.length/2);
 });
 const version=block("VS_VERSION_INFO",0,fixed,52,[
 block("StringFileInfo",1,Buffer.alloc(0),0,[block("040904b0",1,Buffer.alloc(0),0,strings)]),
 block("VarFileInfo",1,Buffer.alloc(0),0,[block("Translation",0,Buffer.concat([word(0x409),word(1200)]),4)])
 ]);
 function header(size,type,name,flags,language){
 return Buffer.concat([dword(size),dword(32),word(0xffff),word(type),word(0xffff),word(name),
 dword(0),word(flags),word(language),dword(0),dword(0)]);
 }
 return Buffer.concat([header(0,0,0,0,0),header(version.length,16,1,0x1030,0x409),pad(version)]);
}
if(require.main===module){
 const info=JSON.parse(fs.readFileSync(process.argv[2],"utf8")).info;
 fs.writeFileSync(process.argv[3],resource(info),{flag:"wx"});
}
module.exports={resource};

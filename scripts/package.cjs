"use strict";
const fs=require("node:fs"),path=require("node:path"),zlib=require("node:zlib");
const table=Array.from({length:256},(_,i)=>{
 for(let j=0;j<8;j++)i=(i&1)?0xedb88320^(i>>>1):i>>>1;
 return i>>>0;
});
function crc32(b){let n=0xffffffff;for(const v of b)n=table[(n^v)&255]^(n>>>8);return (n^0xffffffff)>>>0;}
function zip(root,prefix){
 function walk(dir){return fs.readdirSync(dir,{withFileTypes:true}).flatMap(e=>{
 const f=path.join(dir,e.name);
 if(e.isSymbolicLink())throw Error("Linked package input");
 return e.isDirectory()?walk(f):[f];
 });}
 const files=walk(root).map(f=>[path.relative(root,f).split(path.sep).join("/"),f]).sort((a,b)=>a[0]<b[0]?-1:1);
 const out=[],index=[];let offset=0;
 const date=(2026-1980)*512+12*32+17;
 for(const [relative,file]of files){
 const name=Buffer.from(prefix+"/"+relative),body=fs.readFileSync(file);
 const compressed=zlib.deflateRawSync(body,{level:6}),crc=crc32(body);
 const local=Buffer.alloc(30);local.writeUInt32LE(0x04034b50);local.writeUInt16LE(20,4);
 local.writeUInt16LE(0x800,6);local.writeUInt16LE(8,8);local.writeUInt16LE(date,12);
 local.writeUInt32LE(crc,14);local.writeUInt32LE(compressed.length,18);local.writeUInt32LE(body.length,22);local.writeUInt16LE(name.length,26);
 const central=Buffer.alloc(46);central.writeUInt32LE(0x02014b50);central.writeUInt16LE(20,4);central.writeUInt16LE(20,6);
 central.writeUInt16LE(0x800,8);central.writeUInt16LE(8,10);central.writeUInt16LE(date,14);
 central.writeUInt32LE(crc,16);central.writeUInt32LE(compressed.length,20);central.writeUInt32LE(body.length,24);central.writeUInt16LE(name.length,28);central.writeUInt32LE(offset,42);
 out.push(local,name,compressed);index.push(central,name);
 offset+=local.length+name.length+compressed.length;
 }
 const central=Buffer.concat(index),end=Buffer.alloc(22);
 end.writeUInt32LE(0x06054b50);end.writeUInt16LE(files.length,8);end.writeUInt16LE(files.length,10);
 end.writeUInt32LE(central.length,12);end.writeUInt32LE(offset,16);
 return Buffer.concat([...out,central,end]);
}
if(require.main===module)fs.writeFileSync(process.argv[4],zip(path.resolve(process.argv[2]),process.argv[3]),{flag:"wx"});
module.exports={zip};

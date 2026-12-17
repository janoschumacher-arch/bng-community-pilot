"use strict";
// Use one reviewed rasterization of our own SVG on every build host.
// Regenerate both hashes deliberately when the source artwork changes.
const path=require("node:path"),fs=require("node:fs"),{createHash}=require("node:crypto");
const digest=b=>createHash("sha256").update(b).digest("hex");
const svg=fs.readFileSync(path.join(__dirname,"../frontend/dist/assets/favicon.svg"));
const png=fs.readFileSync(path.join(__dirname,"appicon.png"));
if(digest(svg)!=="30b576e201785505c660cdcf62ed2af03799c65694c7fee1b1e04cc4b60a8be3" ||
   digest(png)!=="3d6ac1e393afd4b9df3cc422784c8814a74d0b490b0ccf883c3ab74857b434fe"){
  throw new Error("Review changed icon artwork and its deterministic build input");
}
const target=path.join(__dirname,"../build/appicon.png"),windows=path.join(path.dirname(target),"windows");
fs.mkdirSync(windows,{recursive:true});
const info={
 FileVersion:"{{.Info.ProductVersion}}",ProductVersion:"{{.Info.ProductVersion}}",
 CompanyName:"{{.Info.CompanyName}}",ProductName:"{{.Info.ProductName}}",
 FileDescription:"{{.Info.Comments}}",OriginalFilename:"BnG-Community-Pilot-0.2.46-P2.exe"
};
fs.writeFileSync(path.join(windows,"info.json"),JSON.stringify({
 fixed:{file_version:info.FileVersion,product_version:info.ProductVersion,flags:"Prerelease"},
 info:{"0407":info,"0409":info}
},null,2));
fs.writeFileSync(target,png);
const previous=path.join(windows,"icon.ico");
if(fs.existsSync(previous))fs.unlinkSync(previous);

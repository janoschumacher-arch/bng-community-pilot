"use strict";
// Rasterize the repository's own portal favicon for Wails' Windows packager.
const path = require("node:path");
const fs = require("node:fs");
const {chromium} = require(process.env.BNG_TEST_PLAYWRIGHT || "playwright-core");
(async () => {
  const source = fs.readFileSync(path.join(__dirname,"../frontend/dist/assets/favicon.svg"));
  const target = path.join(__dirname,"../build/appicon.png");
  const windows = path.join(path.dirname(target),"windows");
  fs.mkdirSync(windows,{recursive:true});
  const info = {
    FileVersion:"{{.Info.ProductVersion}}", ProductVersion:"{{.Info.ProductVersion}}",
    CompanyName:"{{.Info.CompanyName}}", ProductName:"{{.Info.ProductName}}",
    FileDescription:"{{.Info.Comments}}", OriginalFilename:"BnG-Community-Pilot-0.2.46-P2.exe"
  };
  fs.writeFileSync(path.join(windows,"info.json"),JSON.stringify({
    fixed:{file_version:info.FileVersion, product_version:info.ProductVersion,flags:"Prerelease"},
    info:{"0407":info,"0409":info}
  },null,2));
  const browser = await chromium.launch({executablePath:process.env.BNG_TEST_CHROME,headless:true});
  try {
    const tab = await browser.newPage({viewport:{width:512,height:512}});
    await tab.route("**/*",r=>r.abort());
    await tab.setContent('<style>html,body{margin:0}img{display:block;width:512px;height:512px}</style><img src="data:image/svg+xml;base64,'+source.toString("base64")+'">');
    await tab.locator("img").evaluate(img=>img.decode());
    await tab.screenshot({path:target,omitBackground:true});
    const previous = path.join(windows,"icon.ico");
    if(fs.existsSync(previous))fs.unlinkSync(previous);
  } finally {
    await browser.close();
  }
})().catch(error=>{console.error(error);process.exitCode=1;});

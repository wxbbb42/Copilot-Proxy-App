// Reproducible, isolated native / v2.4.3 WebKit comparison. No live bridge or credentials.
const fs=require('node:fs'),os=require('node:os'),path=require('node:path'),{spawnSync}=require('node:child_process');
const root=path.resolve(__dirname,'../..');
const output=path.resolve(process.argv[2]||path.join(root,'output','visual-parity'));
const scratch=fs.mkdtempSync(path.join(os.tmpdir(),'bifrost-visual-'));
const phase='1.25';
function run(program,args,env={}){const r=spawnSync(program,args,{cwd:root,env:{...process.env,...env},stdio:'inherit',timeout:120000});if(r.error)throw r.error;if(r.status!==0)throw Error(program+' exited '+r.status);}
try{
  fs.mkdirSync(output,{recursive:true});
  const ref=path.join(scratch,'reference');
  run('xcrun',['swiftc','-framework','Cocoa','-framework','WebKit',path.join(__dirname,'visual-reference.swift'),'-o',ref]);
  run(ref,[path.join(root,'assets'),output,phase]);
  if(process.argv.includes('--reference-only')) process.exitCode=0;
  else {
    const bundle=path.join(scratch,'Bifröst Visual Test.app','Contents');
    fs.mkdirSync(path.join(bundle,'MacOS'),{recursive:true});fs.mkdirSync(path.join(bundle,'Resources'),{recursive:true});
    const manifest=require('../manifest.json');
    for(const asset of manifest.resources)fs.copyFileSync(path.join(root,'assets',asset),path.join(bundle,'Resources',asset));
    fs.writeFileSync(path.join(bundle,'Info.plist'),'<?xml version="1.0"?><plist version="1.0"><dict><key>CFBundleExecutable</key><string>visual</string><key>CFBundleIdentifier</key><string>com.wxbbb42.bifrost.visual-test</string><key>CFBundlePackageType</key><string>APPL</string></dict></plist>');
    const main=path.join(scratch,'main.swift');
    fs.copyFileSync(path.join(__dirname,'visual-native.swift'),main);
    run('xcrun',['swiftc','-O','-framework','Cocoa',...manifest.sources,main,'-o',path.join(bundle,'MacOS','visual')]);
    run(path.join(bundle,'MacOS','visual'),[output,phase,...(process.argv.includes('--motion')?['--motion']:[]),...(process.argv.includes('--fonts')?['--fonts']:[]),...(process.argv.includes('--label-editor')?['--label-editor']:[])]);
  }
}finally{fs.rmSync(scratch,{recursive:true,force:true});}

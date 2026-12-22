// Resize the user's supplied artwork for the UI and crop the unchanged hello
// portrait for native icons. No generated or repainted character details.
'use strict';
const fs=require('node:fs'),path=require('node:path'),sharp=require('sharp');
const root=path.resolve(__dirname,'..');
const input=process.argv[2]||path.join(root,'assets','mascot');
const art=[
 ['WILMA_pose_hello(1).png','welcome'],
 ['WILMA_pose_point-right.png','pointing'],
 ['WILMA_pose_point-right2.png','pointing-calm'],
 ['WILMA_pose_point-left.png','pointing-left'],
 ['WILMA_pose_point-left3.png','pointing-playful'],
 ['WILMA_pose_think(1).png','thinking'],
 ['WILMA_pose_think2.png','thinking-question'],
 ['WILMA_pose_good-job.png','success'],
 ['WILMA_pose_good-job2.png','success-celebrate']
];
(async()=>{
 fs.mkdirSync(path.join(root,'assets','mascot'),{recursive:true});
 for(const [name,role]of art){
  const supplied=path.join(input,name),source=fs.existsSync(supplied)?supplied:path.join(input,role+'.png'),original=path.join(root,'assets','mascot',role+'.png');
  if(path.resolve(source)!==path.resolve(original))fs.copyFileSync(source,original);
  await sharp(source).resize(512,512,{fit:'inside',withoutEnlargement:true}).png({compressionLevel:9}).toFile(path.join(root,'web','wilma-'+role+'.png'));
 }
 // Head, ears, glasses and horns, with the costume cropped away. The slight
 // transparent padding keeps the silhouette readable against either desktop.
 const face=await sharp(path.join(root,'assets','mascot','welcome.png'))
  .extract({left:120,top:0,width:1000,height:760})
  .resize(512,512,{fit:'contain',background:'#00000000'}).png({compressionLevel:9}).toBuffer();
 fs.writeFileSync(path.join(root,'web','wilma-face.png'),face);
 fs.copyFileSync(path.join(root,'web','wilma-welcome.png'),path.join(root,'web','wilma-avatar-v1.png'));
 const sizes=[16,24,32,48,64,128,256],images=[];
 for(const n of sizes)images.push(await sharp(face).resize(n,n).png().toBuffer());
 const header=Buffer.alloc(6+16*images.length);header.writeUInt16LE(1,2);header.writeUInt16LE(images.length,4);
 let offset=header.length;
 images.forEach((b,i)=>{const at=6+16*i;header[at]=sizes[i]%256;header[at+1]=sizes[i]%256;header.writeUInt16LE(1,at+4);header.writeUInt16LE(32,at+6);header.writeUInt32LE(b.length,at+8);header.writeUInt32LE(offset,at+12);offset+=b.length;});
 const ico=Buffer.concat([header,...images]);
 fs.writeFileSync(path.join(root,'assets','wilma.ico'),ico);
 fs.writeFileSync(path.join(root,'assets','studio.ico'),ico);
 console.log('Nine approved avatars and seven native icon sizes prepared.');
})().catch(e=>{console.error(e);process.exitCode=1});

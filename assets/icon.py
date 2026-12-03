from PIL import Image,ImageDraw
import struct,io,pathlib
root=pathlib.Path(__file__).parent
sizes=[16,24,32,48,64,128,256]; blobs=[]
for n in sizes:
    k=4;w=n*k;im=Image.new('RGBA',(w,w));d=ImageDraw.Draw(im)
    def xy(v): return tuple(round(x*w/256) for x in v)
    d.rounded_rectangle(xy((7,7,249,249)),radius=round(w*.22),fill='#10243A',outline='#34536D',width=max(1,w//72))
    # distinctive ascending candlesticks, large contrast in 16px
    for x,y,h,col in [(63,153,60,'#7EC7D7'),(128,122,69,'#E9B969'),(193,83,68,'#42D4AD')]:
        d.line(xy((x,y-h/2-19,x,y+h/2+19)),fill=col,width=max(2,round(w*12/256)))
        d.rounded_rectangle(xy((x-15,y-h/2,x+15,y+h/2)),radius=round(w*5/256),fill=col)
    im=im.resize((n,n),Image.Resampling.LANCZOS); b=io.BytesIO(); im.save(b,format='PNG');blobs.append(b.getvalue())
# Resource tree with icons (3), group icon (14), IDs 1..7, 101.
# use COFF assembler .rva relocations for resource data entries.
a=['.section .rsrc,"dr"','.p2align 2','root:','.long 0,0','.short 0,0,0,2','.long 3, 0x80000000+(icons-root),14,0x80000000+(groups-root)','icons:','.long 0,0',f'.short 0,0,0,{len(sizes)}']
for i in range(len(sizes)): a.append(f'.long {i+1}, 0x80000000+(lang{i}-root)')
a.extend(['groups:','.long 0,0','.short 0,0,0,1','.long 101,0x80000000+(langg-root)'])
for i in list(range(len(sizes)))+['g']:
 a.extend([f'lang{i}:','.long 0,0','.short 0,0,0,1',f'.long 1033,entry{i}-root'])
offset=0x1c0
offsets=[]
for b in blobs:
 offsets.append(offset);offset=(offset+len(b)+3)&~3
for i,b in enumerate(blobs): a.extend([f'entry{i}:',f'.rva root+{offsets[i]}',f'.long {len(b)},0,0'])
group=struct.pack('<HHH',0,1,len(sizes))+b''.join(struct.pack('<BBBBHHIH',n%256,n%256,0,0,1,32,len(b),i+1) for i,(n,b) in enumerate(zip(sizes,blobs)))
a.extend(['entryg:',f'.rva root+{offset}',f'.long {len(group)},0,0'])
for i,b in list(enumerate(blobs))+[('g',group)]:
 a.extend(['.p2align 2',f'data{i}:']);a.extend('.byte '+','.join(str(x) for x in b[j:j+32]) for j in range(0,len(b),32))
(root/'icon.s').write_text('\n'.join(a)+'\n')

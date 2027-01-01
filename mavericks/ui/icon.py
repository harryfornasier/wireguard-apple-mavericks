# Draws the Aqua-style icon: brushed metal rim, glossy blue field, white keyhole.
import sys
from PIL import Image, ImageDraw, ImageFilter, ImageChops
N=1024
def bez(p): return [tuple((1-t)**3*a+3*(1-t)**2*t*b+3*(1-t)*t*t*c+t**3*e for a,b,c,e in zip(*p)) for t in [i/60 for i in range(61)]]
P=[]
for p in [((9,16.6),(11,15.2),(13,14.6),(15.3,14.4)),((15.3,14.4),(15.8,7.5),(13.2,3.4),(9,1.3)),((9,1.3),(4.8,3.4),(2.2,7.5),(2.7,14.4)),((2.7,14.4),(5,14.6),(7,15.2),(9,16.6))]: P+=bez(p)
def mask(s,dy=0):
    m=Image.new('L',(N,N),0); u=N/18
    ImageDraw.Draw(m).polygon([(N/2+(x*u-N/2)*s, N/2-(y*u-N/2)*s+dy) for x,y in P],fill=255); return m.filter(ImageFilter.GaussianBlur(1.2))
def grad(stops):
    g=Image.new('RGBA',(1,N))
    for y in range(N):
        t=y/(N-1)
        for (a,c),(b,d) in zip(stops,stops[1:]):
            if a<=t<=b: f=(t-a)/(b-a); g.putpixel((0,y),tuple(int(c[i]+(d[i]-c[i])*f) for i in range(3))+(255,)); break
    return g.resize((N,N))
im=Image.new('RGBA',(N,N),(0,0,0,0))
sh=Image.new('RGBA',(N,N),(0,0,0,0)); sh.putalpha(mask(.95,26).filter(ImageFilter.GaussianBlur(22)).point(lambda v:int(v*.5))); im.alpha_composite(sh)
def put(g,m): 
    g=g.copy(); g.putalpha(ImageChops.multiply(g.getchannel('A'),m)); im.alpha_composite(g)
put(grad([(0,(120,124,130)),(1,(70,73,78))]),mask(.97))
put(grad([(0,(252,252,253)),(.35,(196,200,206)),(.55,(226,229,233)),(1,(150,155,162))]),mask(.95))
put(grad([(0,(20,52,104)),(1,(14,66,138))]),mask(.795))
put(grad([(0,(62,128,208)),(.5,(28,92,184)),(1,(74,172,240))]),mask(.77))
def key(dy):
    k=Image.new('L',(N,N),0); d=ImageDraw.Draw(k); d.ellipse([422,338+dy,602,518+dy],fill=255); d.polygon([(482,470+dy),(542,470+dy),(584,700+dy),(440,700+dy)],fill=255); return k.filter(ImageFilter.GaussianBlur(2))
put(Image.new('RGBA',(N,N),(6,34,84,170)),key(10).filter(ImageFilter.GaussianBlur(8)))
put(grad([(0,(255,255,255)),(.33,(255,255,255)),(.7,(206,220,238)),(1,(206,220,238))]),key(0))
gl=Image.new('L',(N,N),0); ImageDraw.Draw(gl).ellipse([-260,-560,N+260,500],fill=255)
gg=Image.new('L',(1,N)); [gg.putpixel((0,y),max(0,int(150-150*max(0,y-100)/620))) for y in range(N)]
g=Image.new('RGBA',(N,N),(255,255,255,255)); g.putalpha(ImageChops.multiply(gl,gg.resize((N,N)))); put(g,mask(.75))
o=sys.argv[1]
im.resize((256,256),Image.LANCZOS).save(o+'/Large.png'); im.resize((64,64),Image.LANCZOS).save(o+'/Icon@2x.png'); im.resize((32,32),Image.LANCZOS).save(o+'/Icon.png')

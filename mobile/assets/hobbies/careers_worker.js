const base = 'https://cdn.jsdelivr.net/pyodide/v0.29.3/full/'
let stream='',py
const write = value => { if(stream.length<48000)stream+=value.slice(0,48000)+'\n' }
self.onmessage=async ({data})=>{
 stream=''
 try {
  if(!py){
    importScripts(base+'pyodide.js')
    py=await loadPyodide({indexURL:base,stdout:write,stderr:write,jsglobals:Object.create(null)})
  }
  await py.loadPackagesFromImports(data.code)
  stream=''
  py.globals.set('_data',JSON.stringify(data.series))
  await py.runPythonAsync("import json,sys,os\nos.environ['MPLBACKEND']='Agg'\nrates=json.loads(_data)\ndel _data")
  const result=await py.runPythonAsync(data.code)
  if(result!==undefined){write(String(result));result?.destroy?.()}
  const images=await py.runPythonAsync(`
def _lifeos_figures():
    import io, base64, sys, json
    plt=sys.modules.get('matplotlib.pyplot')
    images=[]
    if plt:
        for n in plt.get_fignums()[:4]:
            buf=io.BytesIO()
            plt.figure(n).savefig(buf, format='png',dpi=100,bbox_inches='tight')
            if buf.tell()<2000000: images.append(base64.b64encode(buf.getvalue()).decode())
        plt.close('all')
    return json.dumps(images)
_lifeos_figures()`)
  postMessage({id:data.id,output:stream,images:JSON.parse(images)})
 }catch(e){postMessage({id:data.id,output:stream,error:String(e).slice(-6000),images:[]})}
}

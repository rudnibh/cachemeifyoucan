import {useEffect,useRef} from 'react';
import * as echarts from 'echarts';
export function Chart({option,height=260}:{option:echarts.EChartsOption;height?:number}){
 const element=useRef<HTMLDivElement>(null);
 useEffect(()=>{if(!element.current)return;const chart=echarts.init(element.current);chart.setOption({backgroundColor:'transparent',textStyle:{color:'#8d9aac',fontFamily:'system-ui'},color:['#35d7f4','#35d6a0','#a692fb','#f3b65b','#e26e80'],animation:!matchMedia('(prefers-reduced-motion: reduce)').matches,...option});const observer=new ResizeObserver(()=>chart.resize());observer.observe(element.current);return()=>{observer.disconnect();chart.dispose()}},[option]);
 return <div ref={element} style={{height,width:'100%'}} role="img" aria-label="Scientific data chart"/>;
}
export const axes={axisLine:{lineStyle:{color:'#283241'}},axisLabel:{color:'#8d9aac',fontSize:12},splitLine:{lineStyle:{color:'#202937'}}};

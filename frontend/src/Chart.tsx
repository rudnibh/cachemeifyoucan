import {useEffect,useRef} from 'react';
import * as echarts from 'echarts';
import {resolveColors,usePalette} from './theme';
export function Chart({option,height=260}:{option:echarts.EChartsOption;height?:number}){
 const element=useRef<HTMLDivElement>(null);
 const palette=usePalette();
 useEffect(()=>{if(!element.current)return;const chart=echarts.init(element.current);chart.setOption(resolveColors({backgroundColor:'transparent',textStyle:{color:'theme:muted',fontFamily:'system-ui'},color:['theme:blue','theme:green','theme:violet','theme:amber','theme:red'],animation:!matchMedia('(prefers-reduced-motion: reduce)').matches,...option},palette));const observer=new ResizeObserver(()=>chart.resize());observer.observe(element.current);return()=>{observer.disconnect();chart.dispose()}},[option,palette]);
 return <div ref={element} style={{height,width:'100%'}} role="img" aria-label="Scientific data chart"/>;
}
export const axes={axisLine:{lineStyle:{color:'theme:border'}},axisLabel:{color:'theme:muted',fontSize:12},splitLine:{lineStyle:{color:'theme:border'}}};

/*! zustand 5.0.0 (zustand/vanilla), MIT License, Copyright (c) 2019 Paul Henschel */
/* Built from `export { createStore } from 'zustand/vanilla'` with esbuild --bundle --format=esm --minify. */
var S=o=>{let t,s=new Set,c=(e,a)=>{let n=typeof e=="function"?e(t):e;if(!Object.is(n,t)){let b=t;t=a??(typeof n!="object"||n===null)?n:Object.assign({},t,n),s.forEach(l=>l(t,b))}},i=()=>t,r={setState:c,getState:i,getInitialState:()=>u,subscribe:e=>(s.add(e),()=>s.delete(e))},u=t=o(c,i,r);return r},f=o=>o?S(o):S;export{f as createStore};

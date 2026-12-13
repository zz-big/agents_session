import assert from 'node:assert/strict';
import { test } from 'node:test';
import { createDesktopClient } from '../src/bridge/desktop.ts';

const key={agent:'codex',nativeId:'example-session'};
const scope={projects:[{cwd:'/work/example',agents:['codex'],selected:false,available:true}],selected:[],issues:[]};

test('project selection is sent to the real boundary and only the acknowledged scope is returned',async()=>{
 const calls=[];const client=createDesktopClient(async(method,args)=>{calls.push({method,args});return method.endsWith('.SelectProjects')?{...scope,selected:['/work/example'],projects:[{...scope.projects[0],selected:true}]}:scope});
 const signal=new AbortController().signal;
 assert.equal((await client.projects(signal)).selected.length,0);
 const response=await client.selectProjects(['/work/example'],signal);
 assert.deepEqual(response.selected,['/work/example']);
 assert.equal(calls[1].method,'asx/internal/service.Desktop.SelectProjects');
 assert.deepEqual(calls[1].args,[['/work/example']]);
});

test('failed project save never substitutes fixture data or a successful selection',async()=>{
 const failure=new Error('settings not writable');let count=0;
 const client=createDesktopClient(async()=>{count++;throw failure});
 await assert.rejects(client.selectProjects(['/work/example'],new AbortController().signal),failure);
 assert.equal(count,1);
});

test('existing item service is decoded without renumbering zero sequences or unknown values',async()=>{
 let query;
 const client=createDesktopClient(async(method,args)=>{assert.equal(method,'asx/internal/service.Desktop.Items');query=args[0];return{items:[{session:key,turnSeq:0,seq:0,kind:'reasoning',text:null}],toolCalls:null,next:''}});
 const page=await client.loadPage({session:key,fromTurn:0,kind:'reasoning',cursor:''},new AbortController().signal);
 assert.equal(page.items[0].seq,0);assert.equal(page.items[0].text,null);assert.deepEqual(page.toolCalls,[]);
 assert.deepEqual(query.kinds,['reasoning']);assert.equal(query.fromTurn,0);assert.deepEqual(query.session,key);
});

test('unsafe positions and malformed project snapshots fail explicitly',async()=>{
 const signal=new AbortController().signal;
 const unsafe=createDesktopClient(async()=>({items:[{session:key,turnSeq:0,seq:Number.MAX_SAFE_INTEGER+1,kind:'assistant_message',text:'value'}],toolCalls:[],next:''}));
 await assert.rejects(unsafe.loadPage({session:key,fromTurn:0,kind:'assistant_message',cursor:''},signal),/unsafe/);
 const malformed=createDesktopClient(async()=>({projects:'invalid',selected:[],issues:[]}));
 await assert.rejects(malformed.projects(signal),/array/);
});

test('session projection and paged search preserve opaque cursors and nullable title positions',async()=>{
 const requests=[];const client=createDesktopClient(async(method,args)=>{requests.push({method,args});if(method.endsWith('Desktop.Sessions'))return{sessions:[{session:key,title:null,cwd:'/work/example'}],next:'next-session'};return{hits:[{session:key,field:'title',turnSeq:null,itemSeq:null,snippet:'found'}],next:'next-search'}});
 const signal=new AbortController().signal;
 const rows=await client.sessions('opaque',signal);assert.equal(rows.sessions[0].title,null);assert.equal(rows.next,'next-session');
 const hits=await client.search('found','query-cursor',signal);assert.equal(hits.hits[0].target.position,null);assert.equal(hits.next,'next-search');
 assert.equal(requests[1].method,'asx/internal/service.Desktop.Search');assert.equal(requests[1].args[0].cursor,'query-cursor');
});

test('summary reads the desktop session header and rejects a different session',async()=>{
 const signal=new AbortController().signal;
 const client=createDesktopClient(async(method,args)=>{assert.equal(method,'asx/internal/service.Desktop.Session');assert.deepEqual(args,[key]);return{session:key,title:null,cwd:null}});
 const summary=await client.summary(key,signal);assert.equal(summary.title,null);assert.equal(summary.cwd,null);assert.equal(summary.provider,'codex');
 const other=createDesktopClient(async()=>({session:{agent:'codex',nativeId:'other'},title:null,cwd:null}));
 await assert.rejects(other.summary(key,signal),/another session/);
});

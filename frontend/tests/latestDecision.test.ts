import {expect, it} from 'vitest'
import {latestDecision} from '../src/latestDecision'
const review = (revision:number,decision:string,run_id='current') =>
  ({id:String(revision),revision,decision,run_id,comment:'',reviewer_id:'validator'})
const file = {version_id:'v1',version_no:1,filename:'test.xlsx',publication_status:'published',tasks:[],
  reviews:[review(3,'changes_requested'),review(4,'approved'),review(5,'changes_requested','other')]}
it('shows approval after clarification on the same run in either history order',()=>{
  expect(latestDecision(file,'current')).toBe('approved')
  expect(latestDecision({...file,reviews:[...file.reviews].reverse()},'current')).toBe('approved')
  expect(latestDecision(file,'new')).toBeNull()
  expect(latestDecision(file,null)).toBeNull()
})
it('uses the newest revision even if the decision changes back',()=>{
  expect(latestDecision({...file,reviews:[...file.reviews,review(6,'changes_requested')]},'current')).toBe('changes_requested')
})

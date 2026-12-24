// @vitest-environment jsdom
import {afterEach,expect,it,vi} from 'vitest'
import {cleanup,fireEvent,render,screen,waitFor} from '@testing-library/react'
import {FinancialPlan} from '../src/FinancialPlan'
import type {ApiClient,Card} from '../src/apiClient'

afterEach(cleanup)
function show(can_edit:boolean,confirmed?:number){
 const client={
  request:vi.fn().mockResolvedValue({can_edit:false,history:[],period:{can_edit,suggested:2027,source:'Расчёт!F3',confirmed}}),
  json:vi.fn().mockResolvedValue({})
 }
 const card={id:'sample',current_task_id:'task',revision:3} as Card
 const updated=vi.fn().mockResolvedValue(null)
 render(<FinancialPlan client={client as unknown as ApiClient} card={card} onUpdated={updated}/>)
 return {client,updated}
}
it('author can correct a suggestion before confirming',async()=>{
 const {client,updated}=show(true)
 const input=await screen.findByLabelText('Год эффекта')
 expect((input as HTMLInputElement).value).toBe('2027')
 fireEvent.change(input,{target:{value:'2026'}})
 expect((screen.getByText('Подтвердить год и тип') as HTMLButtonElement).disabled).toBe(true)
 fireEvent.change(screen.getByLabelText('Тип эффекта'),{target:{value:'forecast'}})
 fireEvent.click(screen.getByText('Подтвердить год и тип'))
 await waitFor(()=>expect(updated).toHaveBeenCalledOnce())
 expect(client.json).toHaveBeenCalledWith('/api/v1/initiatives/sample/effect-period','PUT',{effect_year:2026,kind:"forecast",task_id:'task',expected_revision:3},expect.any(String))
})
it('validator waits for the author',async()=>{
 show(false)
 await screen.findByText(/Автор ещё не подтвердил/)
 expect(screen.queryByText('Подтвердить год и тип')).toBeNull()
})
it('a locked year is read-only',async()=>{
 show(false,2027)
 await screen.findByText(/Год эффекта подтверждён · 2027/)
 expect(screen.queryByText('Изменить год и тип')).toBeNull()
})
it('sends a signed measurement in kopecks only after all fields are filled',async()=>{
 const {client,updated}=show(true)
 fireEvent.change(await screen.findByLabelText('Тип эффекта'),{target:{value:'actual'}})
 const button=screen.getByText('Подтвердить год и тип') as HTMLButtonElement
 expect(button.disabled).toBe(true)
 fireEvent.change(screen.getByLabelText('Источник замера'),{target:{value:'Сводка №15'}})
 fireEvent.change(screen.getByLabelText('Чистый эффект по замеру, ₽'),{target:{value:'-1 200,50'}})
 expect(button.disabled).toBe(true)
 fireEvent.change(screen.getByLabelText('Как получен результат'),{target:{value:'Расходы выросли на 1 200,50 руб.'}})
 fireEvent.click(button)
 await waitFor(()=>expect(updated).toHaveBeenCalledOnce())
 expect(client.json.mock.calls[0][2].measurement.kopecks).toBe(-120050)
})

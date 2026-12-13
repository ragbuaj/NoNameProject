import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { describe, expect, it } from 'vitest'

import { DynamicFields } from './DynamicFields'
import { toFormValues, toStoredValues, validateValues, type FieldDef, type FormValues } from './values'

const defs: FieldDef[] = [
  { key: 'chassis_no', label: 'No. Rangka', type: 'text', required: true },
  { key: 'engine_cc', label: 'Isi silinder', type: 'number', required: false },
  { key: 'stnk_until', label: 'STNK', type: 'date', required: false },
  { key: 'fuel', label: 'BBM', type: 'choice', required: false, options: ['Bensin', 'Solar'] },
  { key: 'insured', label: 'Asuransi', type: 'boolean', required: true },
  { key: 'old', label: 'Kode lama', type: 'text', required: true, archived: true },
]

let latest: FormValues = {}

function Harness({ initial = {} }: { initial?: FormValues }) {
  const [values, setValues] = useState(initial)
  return (
    <DynamicFields
      defs={defs}
      values={values}
      errors={{ engine_cc: 'invalid' }}
      onChange={(v) => {
        latest = v
        setValues(v)
      }}
    />
  )
}

describe('DynamicFields', () => {
  it('renders an input per active field and reports what is typed', async () => {
    const user = userEvent.setup()
    render(<Harness />)

    const chassis = screen.getByLabelText(/^No\. Rangka/)
    expect(chassis).toHaveAttribute('aria-required', 'true')
    await user.type(chassis, 'MH1')
    const engineCc = screen.getByLabelText(/^Isi silinder/)
    expect(engineCc).not.toHaveAttribute('aria-required')
    await user.type(engineCc, '149,5')
    await user.click(screen.getByLabelText(/^BBM/))
    await user.click(screen.getByRole('option', { name: 'Solar' }))
    const insured = screen.getByLabelText(/^Asuransi/)
    expect(insured).toHaveAttribute('aria-required', 'true')
    await user.click(insured)
    await user.click(screen.getByRole('option', { name: 'Tidak' }))

    const dateButton = screen.getByLabelText(/^STNK/)
    expect(dateButton).toHaveAttribute('type', 'button')
    expect(dateButton).toHaveTextContent('Pilih tanggal')
    expect(screen.queryByLabelText(/Kode lama/)).not.toBeInTheDocument()
    expect(screen.getByLabelText(/^Isi silinder/)).toHaveAttribute('aria-invalid', 'true')
    expect(screen.getByLabelText(/^Isi silinder/)).toHaveAccessibleDescription(/tanpa pemisah ribuan/)
    expect(toStoredValues(defs, latest)).toEqual({ chassis_no: 'MH1', engine_cc: 149.5, fuel: 'Solar', insured: false })
  })

  it('keeps a stored option that was removed since', async () => {
    const user = userEvent.setup()
    render(<Harness initial={{ fuel: 'Gas' }} />)
    const trigger = screen.getByLabelText(/^BBM/)
    expect(trigger).toHaveTextContent('Gas (pilihan lama)')
    await user.click(trigger)
    expect(screen.getByRole('option', { name: 'Gas (pilihan lama)' })).toBeInTheDocument()
  })

  it('marks an invalid date picker trigger with aria-invalid and aria-describedby', () => {
    render(<DynamicFields defs={defs} values={{}} errors={{ stnk_until: 'required' }} onChange={() => {}} />)
    const trigger = screen.getByLabelText(/^STNK/)
    expect(trigger).toHaveAttribute('aria-invalid', 'true')
    const describedBy = trigger.getAttribute('aria-describedby')
    expect(describedBy).toBeTruthy()
    const errEl = document.getElementById(describedBy!)
    expect(errEl).toHaveTextContent('Wajib diisi.')
  })

  it('allows selecting a choice option literally named __none__', async () => {
    const user = userEvent.setup()
    const customDefs: FieldDef[] = [
      { key: 'code', label: 'Kode khusus', type: 'choice', required: false, options: ['__none__', 'A'] },
    ]
    let picked: FormValues = {}
    function CustomHarness() {
      const [values, setValues] = useState<FormValues>({})
      return (
        <DynamicFields
          defs={customDefs}
          values={values}
          errors={{}}
          onChange={(v) => {
            picked = v
            setValues(v)
          }}
        />
      )
    }
    render(<CustomHarness />)
    await user.click(screen.getByLabelText(/^Kode khusus/))
    await user.click(screen.getByRole('option', { name: '__none__' }))
    expect(picked.code).toBe('__none__')
  })
})

describe('values', () => {
  it('checks required fields and number shapes', () => {
    expect(validateValues(defs, {})).toEqual({ chassis_no: 'required', insured: 'required' })
    const base = { chassis_no: 'x', insured: 'true' }
    for (const bad of ['abc', '1.500', '1.234.567', '1e3', '0,1234567', '1234567890123456']) {
      expect(validateValues(defs, { ...base, engine_cc: bad }), bad).toEqual({ engine_cc: 'invalid' })
    }
    for (const good of ['0', '-3', '149,5', '149.5', '0.125']) {
      expect(validateValues(defs, { ...base, engine_cc: good }), good).toEqual({})
    }
  })

  it('round-trips stored values and accepts an unchanged removed option', () => {
    const stored = { chassis_no: 'x', engine_cc: 1.125, insured: false, fuel: 'Gas' }
    const form = toFormValues(defs, stored)
    expect(form).toEqual({ chassis_no: 'x', engine_cc: '1,125', insured: 'false', fuel: 'Gas' })
    expect(validateValues(defs, form, stored)).toEqual({})
    expect(toStoredValues(defs, form)).toEqual(stored)
    expect(validateValues(defs, form)).toEqual({ fuel: 'invalid' })
  })
})

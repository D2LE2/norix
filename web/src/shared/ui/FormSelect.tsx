import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'

type Option = { value: string; label: string }

type Props = {
  id?: string
  name?: string
  value: string
  onValueChange: (value: string) => void
  options: Option[]
  placeholder?: string
  disabled?: boolean
  className?: string
  /** Uncontrolled native fallback name for FormData forms (hidden input). */
  formValue?: boolean
}

/** Controlled shadcn Select for known option lists (#222). */
export function FormSelect({
  id,
  name,
  value,
  onValueChange,
  options,
  placeholder,
  disabled,
  className,
  formValue = false,
}: Props) {
  return (
    <>
      {formValue && name ? <input type="hidden" name={name} value={value} /> : null}
      <Select value={value} onValueChange={onValueChange} disabled={disabled}>
        <SelectTrigger id={id} className={className} size="default">
          <SelectValue placeholder={placeholder} />
        </SelectTrigger>
        <SelectContent>
          {options.map((opt) => (
            <SelectItem key={opt.value} value={opt.value}>
              {opt.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </>
  )
}

import type { ReactNode } from 'react'

import { Modal, type ModalProps } from '@/components/Modal'
import { BottomSheet } from '@/shell/BottomSheet'
import { useIsMobile } from '@/shell/hooks'

export interface FormModalProps {
  open: boolean
  title: string
  description?: string
  onClose: () => void
  children: ReactNode
  footer?: ReactNode
  size?: ModalProps['size']
  closeLabel?: string
  className?: string
}

/**
 * Responsive form container: renders a centered Modal on desktop and a
 * BottomSheet on phones so short forms stay thumb-friendly across viewports.
 */
export function FormModal({
  open,
  title,
  description,
  onClose,
  children,
  footer,
  size = 'md',
  closeLabel,
  className,
}: FormModalProps) {
  const mobile = useIsMobile()

  if (mobile) {
    return (
      <BottomSheet open={open} title={title} onClose={onClose} footer={footer}>
        {description && <p className="mb-3 text-xs font-medium text-ink-secondary">{description}</p>}
        {children}
      </BottomSheet>
    )
  }

  return (
    <Modal
      open={open}
      title={title}
      description={description}
      onClose={onClose}
      footer={footer}
      size={size}
      closeLabel={closeLabel}
      className={className}
    >
      {children}
    </Modal>
  )
}

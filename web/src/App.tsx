import { LocaleProvider } from '@/components/ui/language-toggle'
import { ToastProvider } from '@/components/ui/toast'
import { TooltipProvider } from '@/components/ui/tooltip'
import { PermissionsProvider } from '@/shell/permissions'
import { RouterProvider } from '@/shell/router'
import { Shell } from '@/shell/Shell'

// Layout, menu and screens live in src/shell (docs/shell-web.md).
export default function App() {
  return (
    <TooltipProvider>
      <ToastProvider>
        <LocaleProvider>
          <RouterProvider>
            <PermissionsProvider>
              <Shell />
            </PermissionsProvider>
          </RouterProvider>
        </LocaleProvider>
      </ToastProvider>
    </TooltipProvider>
  )
}

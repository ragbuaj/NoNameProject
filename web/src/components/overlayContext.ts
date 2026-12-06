import { createContext, useContext } from 'react'

/** True inside an Overlay: forms then hide their own heading, the overlay already shows the title. */
export const InOverlay = createContext(false)
export const useInOverlay = () => useContext(InOverlay)

import { createContext, useContext } from 'react'
import { guest } from './client'

export const GuestClientContext = createContext(guest)
export const useGuest = () => useContext(GuestClientContext)

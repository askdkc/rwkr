import { clsx, type ClassValue } from 'clsx'
import { twMerge } from 'tailwind-merge'

export const cn = (...args: ClassValue[]) => twMerge(clsx(args))
export type WithoutChildren<T> = Omit<T, 'children'>
export type WithElementRef<T, E extends HTMLElement = HTMLElement> = T & {ref?: E | null}

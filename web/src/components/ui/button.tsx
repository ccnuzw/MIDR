import { cva } from 'class-variance-authority';
import type { ComponentProps } from 'react';
import { cn } from '@/lib/utils';

const buttonStyles = cva(
  'inline-flex min-h-10 items-center rounded-lg bg-primary px-4 text-sm font-medium text-primary-foreground focus-visible:outline-2 focus-visible:outline-offset-4 disabled:opacity-55',
);

export function Button({ className, ...props }: ComponentProps<'button'>) {
  return <button type="button" className={cn(buttonStyles(), className)} {...props} />;
}

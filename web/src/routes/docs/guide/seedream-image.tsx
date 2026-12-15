import { createFileRoute } from '@tanstack/react-router'
import SeedreamImage from '@/content/docs/zh/guide/seedream-image.mdx'

export const Route = createFileRoute('/docs/guide/seedream-image')({
  component: () => <SeedreamImage />,
})

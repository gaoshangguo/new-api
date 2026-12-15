import { createFileRoute } from '@tanstack/react-router'
import VoiceClone from '@/content/docs/zh/guide/voice-clone.mdx'

export const Route = createFileRoute('/docs/guide/voice-clone')({
  component: () => <VoiceClone />,
})

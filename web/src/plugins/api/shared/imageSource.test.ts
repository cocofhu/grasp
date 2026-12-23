import { describe, expect, it } from 'vitest'
import { imgSrc } from './imageSource'

describe('imgSrc', () => {
  it('prefers blob ref URL over inline data', () => {
    expect(imgSrc({ ref: 'blob:abc123', data: 'xx', mimeType: 'image/png' })).toBe('/api/blobs/abc123')
    expect(imgSrc({ data: 'QUJD', mimeType: 'image/png' })).toBe('data:image/png;base64,QUJD')
    expect(imgSrc({ mimeType: 'image/png' })).toBe('')
  })

  it('prefers explicit image URL over blob ref (g2.1)', () => {
    expect(
      imgSrc({
        url: '/image.png?token=abc',
        ref: 'blob:abc123',
        mimeType: 'image/png',
      }),
    ).toBe('/image.png?token=abc')
  })

  it('prefers a live image URL over inline data', () => {
    expect(
      imgSrc({ url: 'data:image/png;base64,LIVE', data: 'QUJD', mimeType: 'image/png' }),
    ).toBe('data:image/png;base64,LIVE')
    expect(imgSrc({ data: 'QUJD', mimeType: 'image/png' })).toBe('data:image/png;base64,QUJD')
  })
})

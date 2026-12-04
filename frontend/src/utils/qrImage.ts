import QRCode from 'qrcode'

// Render text as a QR code image entirely in the browser. Login / registration
// URLs must never be sent to a third-party QR service.
//
// Error correction "L" keeps long URLs (e.g. the Feishu app-creation link)
// scannable: fewer, larger modules at the same pixel size.
export function renderQrDataUrl(text: string, width = 320): Promise<string> {
  return QRCode.toDataURL(text, {
    errorCorrectionLevel: 'L',
    margin: 2,
    width,
    color: { dark: '#000000', light: '#ffffff' },
  })
}

// Downscale an image file to max 1568px on its longest side (the size
// Claude vision downsamples to anyway) and return {mediaType, data(base64), url}.
const MAX = 1568;

export async function prepareImage(file) {
  const bmp = await createImageBitmap(file);
  const scale = Math.min(1, MAX / Math.max(bmp.width, bmp.height));
  const canvas = document.createElement('canvas');
  canvas.width = Math.round(bmp.width * scale);
  canvas.height = Math.round(bmp.height * scale);
  canvas.getContext('2d').drawImage(bmp, 0, 0, canvas.width, canvas.height);
  // PNG stays PNG (transparency); everything else becomes JPEG.
  const mediaType = file.type === 'image/png' ? 'image/png' : 'image/jpeg';
  const url = canvas.toDataURL(mediaType, 0.85);
  return { mediaType, data: url.split(',')[1] };
}

export const imageSrc = (img) => `data:${img.mediaType};base64,${img.data}`;

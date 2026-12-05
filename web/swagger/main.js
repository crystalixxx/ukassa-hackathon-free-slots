import 'swagger-ui-dist/swagger-ui.css'
import bundle from 'swagger-ui-dist/swagger-ui-bundle.js?url'
import spec from '../../api/openapi.json'

const script = document.createElement('script')
script.src = bundle
script.onload = () =>
  window.SwaggerUIBundle({
    dom_id: '#swagger-ui',
    spec: { ...spec, servers: [{ url: '/api', description: 'Booking + Agent' }] },
    deepLinking: true,
    validatorUrl: null,
  })
document.head.appendChild(script)

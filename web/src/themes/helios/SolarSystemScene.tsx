import { useEffect, useRef, useState } from 'react';
import * as THREE from 'three';
import { OrbitControls } from 'three/addons/controls/OrbitControls.js';
import { CSS2DObject, CSS2DRenderer } from 'three/addons/renderers/CSS2DRenderer.js';
import { EffectComposer } from 'three/addons/postprocessing/EffectComposer.js';
import { RenderPass } from 'three/addons/postprocessing/RenderPass.js';
import { UnrealBloomPass } from 'three/addons/postprocessing/UnrealBloomPass.js';
import type { Metric, Service } from '../../types';
import type { SolarRoute } from '../../resources';
import SolarSystemFallback from './SolarSystemFallback';

interface PlanetRuntime {
  id: string;
  group: THREE.Group;
  sphere: THREE.Mesh<THREE.SphereGeometry, THREE.MeshPhysicalMaterial>;
  atmosphere: THREE.Mesh<THREE.SphereGeometry, THREE.MeshBasicMaterial>;
  radius: number;
  planetRadius: number;
  angleOffset: number;
  speed: number;
  focus: number;
  hover: number;
  angle: number;
  label: HTMLButtonElement;
  labelObject: CSS2DObject;
  health: HTMLElement;
  orbitMaterial: THREE.LineBasicMaterial;
  orbitOpacity: number;
  selectionRing: THREE.Group;
  selectionMaterial: THREE.MeshBasicMaterial;
  satellites: Array<{
    pivot: THREE.Group;
    material: THREE.MeshStandardMaterial;
    orbitMaterial: THREE.LineBasicMaterial;
    labelObject: CSS2DObject;
    offset: number;
    speed: number;
  }>;
}

interface RouteRuntime {
  id: string;
  source: PlanetRuntime;
  target: PlanetRuntime;
  curve: THREE.CubicBezierCurve3;
  line: THREE.Line<THREE.BufferGeometry, THREE.ShaderMaterial>;
  positions: Float32Array;
  packets: THREE.Group[];
  packetMaterial: THREE.MeshBasicMaterial;
  glowMaterial: THREE.SpriteMaterial;
  active: number;
  signature: string;
}

interface CameraTransition {
  elapsed: number;
  duration: number;
  startTarget: THREE.Vector3;
  endTarget: THREE.Vector3;
  start: THREE.Spherical;
  end: THREE.Spherical;
  startFov: number;
  endFov: number;
}

interface SolarSystemSceneProps {
  services: Service[];
  metrics: Metric[];
  routes: SolarRoute[];
  selectedId: string | null;
  paused: boolean;
  resetSignal: number;
  onSelect: (id: string) => void;
  onHome: () => void;
}

const planetColors: Record<string, string> = {
  flink: '#42d7e7',
  starrocks: '#9b86ff',
  rustfs: '#ffad55',
};

const defaultTarget = new THREE.Vector3(-1.15, 0, 0);
const defaultSpherical = new THREE.Spherical(19.4, 1.03, 0);
const tempVector = new THREE.Vector3();
const tempVectorB = new THREE.Vector3();
const tempVectorC = new THREE.Vector3();

function randomGenerator(seed: number) {
  let value = seed;
  return () => {
    value = (value * 16807) % 2147483647;
    return (value - 1) / 2147483646;
  };
}

function orbitGeometry(radius: number, flatten = .58) {
  const points = Array.from({ length: 192 }, (_, index) => {
    const angle = index / 192 * Math.PI * 2;
    return new THREE.Vector3(Math.cos(angle) * radius, 0, Math.sin(angle) * radius * flatten);
  });
  return new THREE.BufferGeometry().setFromPoints(points);
}

function createGlowTexture() {
  const canvas = document.createElement('canvas');
  canvas.width = 128;
  canvas.height = 128;
  const context = canvas.getContext('2d')!;
  const gradient = context.createRadialGradient(64, 64, 0, 64, 64, 64);
  gradient.addColorStop(0, 'rgba(255,255,255,1)');
  gradient.addColorStop(.12, 'rgba(255,255,255,.95)');
  gradient.addColorStop(.36, 'rgba(255,255,255,.28)');
  gradient.addColorStop(1, 'rgba(255,255,255,0)');
  context.fillStyle = gradient;
  context.fillRect(0, 0, 128, 128);
  return new THREE.CanvasTexture(canvas);
}

function createSurfaceTexture(id: string, color: string) {
  const canvas = document.createElement('canvas');
  canvas.width = 512;
  canvas.height = 256;
  const context = canvas.getContext('2d')!;
  const image = context.createImageData(canvas.width, canvas.height);
  const base = new THREE.Color(color);
  const random = randomGenerator(id === 'flink' ? 31 : id === 'starrocks' ? 67 : id === 'sun' ? 101 : 43);
  for (let y = 0; y < canvas.height; y++) {
    const ny = y / canvas.height;
    for (let x = 0; x < canvas.width; x++) {
      const nx = x / canvas.width;
      const index = (y * canvas.width + x) * 4;
      const noise = random() - .5;
      const swirl = Math.sin(ny * 39 + Math.sin(nx * 13 + ny * 8) * 2.8);
      const cloud = Math.sin(nx * 24 + Math.cos(ny * 19) * 2) * Math.cos(ny * 27 - nx * 5);
      const terrain = Math.sin(nx * 51 + ny * 17) * Math.sin(ny * 43 - nx * 9);
      let shade = .68 + swirl * .13 + cloud * .12 + noise * .12;
      if (id === 'rustfs') shade = .64 + terrain * .18 + cloud * .08 + noise * .16;
      if (id === 'starrocks') shade = .72 + cloud * .22 + swirl * .07 + noise * .07;
      if (id === 'sun') shade = .9 + swirl * .12 + terrain * .08 + noise * .18;
      image.data[index] = Math.min(255, (base.r * shade + .08) * 255);
      image.data[index + 1] = Math.min(255, (base.g * shade + .08) * 255);
      image.data[index + 2] = Math.min(255, (base.b * shade + .1) * 255);
      image.data[index + 3] = 255;
    }
  }
  context.putImageData(image, 0, 0);
  const texture = new THREE.CanvasTexture(canvas);
  texture.colorSpace = THREE.SRGBColorSpace;
  texture.wrapS = THREE.RepeatWrapping;
  texture.anisotropy = 4;
  return texture;
}

function createRouteMaterial(color: string) {
  return new THREE.ShaderMaterial({
    uniforms: {
      uTime: { value: 0 },
      uColor: { value: new THREE.Color(color) },
      uActive: { value: .5 },
      uStrength: { value: 1 },
    },
    vertexShader: `
      attribute float aProgress;
      varying float vProgress;
      void main() {
        vProgress = aProgress;
        gl_Position = projectionMatrix * modelViewMatrix * vec4(position, 1.0);
      }
    `,
    fragmentShader: `
      uniform float uTime;
      uniform vec3 uColor;
      uniform float uActive;
      uniform float uStrength;
      varying float vProgress;
      void main() {
        float travel = fract(vProgress * 1.35 - uTime * .19);
        float pulse = pow(max(0.0, 1.0 - abs(travel - .5) * 2.0), 22.0);
        float echo = pow(max(0.0, 1.0 - abs(fract(vProgress * 2.7 - uTime * .11) - .5) * 2.0), 34.0);
        float alpha = (.11 + uActive * .2 + (pulse + echo * .45) * uStrength) * (.48 + uActive * .52);
        gl_FragColor = vec4(uColor * (1.0 + pulse * 2.8 + echo), alpha);
      }
    `,
    transparent: true,
    depthWrite: false,
    blending: THREE.AdditiveBlending,
  });
}

export default function SolarSystemScene({ services, metrics, routes, selectedId, paused, resetSignal, onSelect, onHome }: SolarSystemSceneProps) {
  const host = useRef<HTMLDivElement>(null);
  const servicesRef = useRef(services);
  const routesRef = useRef(routes);
  const selectedRef = useRef(selectedId);
  const pausedRef = useRef(paused);
  const resetRef = useRef(resetSignal);
  const onSelectRef = useRef(onSelect);
  const onHomeRef = useRef(onHome);
  const [error, setError] = useState(false);
  const serviceLayout = services.map((service) => `${service.id}:${service.nodes}`).join('|');
  const routeLayout = routes.map((route) => route.id).join('|');
  servicesRef.current = services;
  routesRef.current = routes;
  selectedRef.current = selectedId;
  pausedRef.current = paused;
  resetRef.current = resetSignal;
  onSelectRef.current = onSelect;
  onHomeRef.current = onHome;

  useEffect(() => {
    const element = host.current;
    if (!element) return;
    let renderer: THREE.WebGLRenderer;
    try {
      renderer = new THREE.WebGLRenderer({ antialias: true, powerPreference: 'high-performance' });
    } catch {
      setError(true);
      return;
    }

    const reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
    const scene = new THREE.Scene();
    scene.background = new THREE.Color('#040812');
    scene.fog = new THREE.FogExp2('#050a16', .009);
    const camera = new THREE.PerspectiveCamera(42, 1, .05, 180);
    camera.position.copy(defaultTarget).add(new THREE.Vector3().setFromSpherical(defaultSpherical));
    camera.lookAt(defaultTarget);
    renderer.setPixelRatio(Math.min(window.devicePixelRatio, 1.5));
    renderer.outputColorSpace = THREE.SRGBColorSpace;
    renderer.toneMapping = THREE.ACESFilmicToneMapping;
    renderer.toneMappingExposure = 1.08;
    renderer.domElement.setAttribute('aria-label', '交互式太阳系集群视图。点击行星聚焦，点击太阳返回全景。');
    element.appendChild(renderer.domElement);

    const labels = new CSS2DRenderer();
    labels.domElement.style.position = 'absolute';
    labels.domElement.style.inset = '0';
    labels.domElement.style.pointerEvents = 'none';
    element.appendChild(labels.domElement);

    const composer = new EffectComposer(renderer);
    composer.addPass(new RenderPass(scene, camera));
    const bloom = new UnrealBloomPass(new THREE.Vector2(1, 1), .58, .52, .78);
    composer.addPass(bloom);

    const controls = new OrbitControls(camera, renderer.domElement);
    controls.target.copy(defaultTarget);
    controls.enableDamping = !reducedMotion;
    controls.dampingFactor = .07;
    controls.enablePan = false;
    controls.minDistance = 3.4;
    controls.maxDistance = 27;
    controls.minPolarAngle = Math.PI * .15;
    controls.maxPolarAngle = Math.PI * .49;
    controls.rotateSpeed = .55;
    controls.zoomSpeed = .7;

    scene.add(new THREE.HemisphereLight(0xbfd8ff, 0x111326, 1.45));
    const keyLight = new THREE.DirectionalLight(0xe8f4ff, 3.8);
    keyLight.position.set(-5, 9, 8);
    scene.add(keyLight);
    const rimLight = new THREE.DirectionalLight(0x8d79ff, 2.2);
    rimLight.position.set(8, 2, -6);
    scene.add(rimLight);
    const coreLight = new THREE.PointLight(0xffb74f, 38, 15, 1.5);
    scene.add(coreLight);

    const random = randomGenerator(73);
    const starPositions = new Float32Array(1100 * 3);
    const starColors = new Float32Array(1100 * 3);
    const starColor = new THREE.Color();
    for (let index = 0; index < 1100; index++) {
      starPositions[index * 3] = (random() - .5) * 75;
      starPositions[index * 3 + 1] = (random() - .5) * 42;
      starPositions[index * 3 + 2] = (random() - .5) * 60 - 10;
      starColor.set(index % 7 === 0 ? '#9fb7ff' : index % 11 === 0 ? '#8eeeff' : '#ffffff');
      const brightness = .35 + random() * .65;
      starColors[index * 3] = starColor.r * brightness;
      starColors[index * 3 + 1] = starColor.g * brightness;
      starColors[index * 3 + 2] = starColor.b * brightness;
    }
    const starsGeometry = new THREE.BufferGeometry();
    starsGeometry.setAttribute('position', new THREE.BufferAttribute(starPositions, 3));
    starsGeometry.setAttribute('color', new THREE.BufferAttribute(starColors, 3));
    const stars = new THREE.Points(starsGeometry, new THREE.PointsMaterial({ size: .055, transparent: true, opacity: .78, vertexColors: true, depthWrite: false, blending: THREE.AdditiveBlending }));
    scene.add(stars);

    const textures = new Set<THREE.Texture>();
    const glowTexture = createGlowTexture();
    textures.add(glowTexture);
    const core = new THREE.Group();
    const sunTexture = createSurfaceTexture('sun', '#ffae35');
    textures.add(sunTexture);
    const sunMaterial = new THREE.MeshPhysicalMaterial({ map: sunTexture, emissiveMap: sunTexture, color: '#ffe2a0', emissive: '#ff8d24', emissiveIntensity: .82, roughness: .72, metalness: 0 });
    const sun = new THREE.Mesh(new THREE.SphereGeometry(1.24, 64, 64), sunMaterial);
    sun.userData.serviceId = 'core';
    core.add(sun);
    const corona = new THREE.Sprite(new THREE.SpriteMaterial({ map: glowTexture, color: '#ffae42', transparent: true, opacity: .4, depthWrite: false, blending: THREE.AdditiveBlending }));
    corona.scale.setScalar(5.2);
    core.add(corona);
    const outerCorona = new THREE.Sprite(new THREE.SpriteMaterial({ map: glowTexture, color: '#ff7c2e', transparent: true, opacity: .2, depthWrite: false, blending: THREE.AdditiveBlending }));
    outerCorona.scale.setScalar(7.4);
    core.add(outerCorona);
    const coreRings = new THREE.Group();
    [1.52, 1.73].forEach((radius, index) => {
      const ring = new THREE.Mesh(new THREE.TorusGeometry(radius, index ? .008 : .014, 8, 180), new THREE.MeshBasicMaterial({ color: index ? '#ffca72' : '#fff0ae', transparent: true, opacity: index ? .24 : .55, blending: THREE.AdditiveBlending, depthWrite: false }));
      ring.rotation.set(Math.PI / 2 + index * .2, index * .22, -.12);
      coreRings.add(ring);
    });
    const panelGeometry = new THREE.BoxGeometry(.16, .025, .25);
    const panelMaterial = new THREE.MeshBasicMaterial({ color: '#ffc66d', transparent: true, opacity: .72 });
    for (let index = 0; index < 28; index++) {
      const angle = index / 28 * Math.PI * 2;
      const panel = new THREE.Mesh(panelGeometry, panelMaterial);
      panel.position.set(Math.cos(angle) * 1.63, 0, Math.sin(angle) * 1.63);
      panel.rotation.y = -angle;
      coreRings.add(panel);
    }
    coreRings.rotation.x = .2;
    core.add(coreRings);
    scene.add(core);

    const coreLabel = document.createElement('button');
    coreLabel.className = 'solar-core-home';
    coreLabel.style.pointerEvents = 'auto';
    coreLabel.setAttribute('aria-label', '点击太阳返回太阳系全景');
    const coreName = document.createElement('strong');
    coreName.textContent = 'LAKE CORE';
    const coreAction = document.createElement('small');
    coreAction.textContent = 'SYSTEM HOME · 0';
    coreLabel.append(coreName, coreAction);
    coreLabel.addEventListener('click', () => onHomeRef.current());
    const coreLabelObject = new CSS2DObject(coreLabel);
    coreLabelObject.position.set(0, -1.78, 0);
    core.add(coreLabelObject);

    const planets: PlanetRuntime[] = [];
    const planetMeshes: THREE.Mesh[] = [];
    const currentServices = servicesRef.current;
    currentServices.forEach((service, index) => {
      const color = planetColors[service.id] ?? '#6f8fe0';
      const radius = 4.1 + index * 1.85;
      const orbitOpacity = .24 - index * .025;
      const orbitMaterial = new THREE.LineBasicMaterial({ color, transparent: true, opacity: orbitOpacity, blending: THREE.AdditiveBlending, depthWrite: false });
      const orbit = new THREE.LineLoop(orbitGeometry(radius), orbitMaterial);
      scene.add(orbit);

      const group = new THREE.Group();
      const texture = createSurfaceTexture(service.id, color);
      textures.add(texture);
      const material = new THREE.MeshPhysicalMaterial({ map: texture, color: '#ffffff', emissiveMap: texture, emissive: color, emissiveIntensity: .16, roughness: .53, metalness: .08, clearcoat: .8, clearcoatRoughness: .25, transparent: true, opacity: 1 });
      const planetRadius = .61 + Math.min(service.nodes, 6) * .018;
      const sphere = new THREE.Mesh(new THREE.SphereGeometry(planetRadius, 64, 64), material);
      sphere.userData.serviceId = service.id;
      group.add(sphere);
      planetMeshes.push(sphere);
      const atmosphere = new THREE.Mesh(new THREE.SphereGeometry(planetRadius * 1.13, 40, 40), new THREE.MeshBasicMaterial({ color, transparent: true, opacity: .13, side: THREE.BackSide, depthWrite: false, blending: THREE.AdditiveBlending }));
      group.add(atmosphere);
      const equator = new THREE.Mesh(new THREE.TorusGeometry(planetRadius * 1.16, .012, 6, 100), new THREE.MeshBasicMaterial({ color, transparent: true, opacity: .48, blending: THREE.AdditiveBlending, depthWrite: false }));
      equator.rotation.set(Math.PI / 2 + .24, .16, .2);
      group.add(equator);
      scene.add(group);

      const selectionMaterial = new THREE.MeshBasicMaterial({ color, transparent: true, opacity: 0, blending: THREE.AdditiveBlending, depthWrite: false });
      const selectionRing = new THREE.Group();
      for (let arc = 0; arc < 4; arc++) {
        const segment = new THREE.Mesh(new THREE.TorusGeometry(planetRadius * 1.58, .012, 5, 40, Math.PI * .34), selectionMaterial);
        segment.rotation.z = arc * Math.PI / 2;
        selectionRing.add(segment);
      }
      selectionRing.visible = false;
      group.add(selectionRing);

      const label = document.createElement('button');
      label.className = `solar-planet-label ${service.id}`;
      label.style.setProperty('--planet-color', color);
      label.style.pointerEvents = 'auto';
      label.setAttribute('aria-label', `聚焦 ${service.name} 集群`);
      const name = document.createElement('strong');
      name.textContent = service.name;
      const health = document.createElement('small');
      health.className = 'planet-health';
      label.append(name, health);
      label.addEventListener('click', () => onSelectRef.current(service.id));
      const labelObject = new CSS2DObject(label);
      labelObject.position.set(0, -planetRadius - .48, 0);
      group.add(labelObject);

      const runtime: PlanetRuntime = {
        id: service.id,
        group,
        sphere,
        atmosphere,
        radius,
        planetRadius,
        angleOffset: [.28, 2.42, 4.5][index % 3],
        speed: [.022, .016, .011][index % 3],
        focus: 0,
        hover: 0,
        angle: 0,
        label,
        labelObject,
        health,
        orbitMaterial,
        orbitOpacity,
        selectionRing,
        selectionMaterial,
        satellites: [],
      };

      for (let nodeIndex = 0; nodeIndex < service.nodes; nodeIndex++) {
        const satelliteRadius = .96 + Math.floor(nodeIndex / 3) * .25;
        const satelliteOrbitMaterial = new THREE.LineBasicMaterial({ color, transparent: true, opacity: .12, blending: THREE.AdditiveBlending, depthWrite: false });
        const satelliteOrbit = new THREE.LineLoop(orbitGeometry(satelliteRadius, .82), satelliteOrbitMaterial);
        satelliteOrbit.rotation.x = .28 + nodeIndex * .13;
        group.add(satelliteOrbit);
        const pivot = new THREE.Group();
        pivot.rotation.x = .28 + nodeIndex * .13;
        group.add(pivot);
        const moonMaterial = new THREE.MeshStandardMaterial({ color: '#e8f3ff', emissive: color, emissiveIntensity: .65, roughness: .35, metalness: .2, transparent: true });
        const moon = new THREE.Mesh(new THREE.SphereGeometry(.085, 20, 20), moonMaterial);
        moon.position.set(satelliteRadius, 0, 0);
        pivot.add(moon);
        const moonGlow = new THREE.Sprite(new THREE.SpriteMaterial({ map: glowTexture, color, transparent: true, opacity: .5, depthWrite: false, blending: THREE.AdditiveBlending }));
        moonGlow.scale.setScalar(.48);
        moon.add(moonGlow);
        const satelliteLabel = document.createElement('span');
        satelliteLabel.className = 'solar-satellite-label';
        satelliteLabel.textContent = service.id === 'flink' ? (nodeIndex === 0 ? 'JobManager' : `TaskManager ${nodeIndex}`) : service.id === 'starrocks' ? (nodeIndex === 0 ? 'FE' : `BE ${nodeIndex}`) : `Node ${nodeIndex + 1}`;
        const satelliteLabelObject = new CSS2DObject(satelliteLabel);
        satelliteLabelObject.visible = false;
        satelliteLabelObject.position.set(0, .19, 0);
        moon.add(satelliteLabelObject);
        runtime.satellites.push({ pivot, material: moonMaterial, orbitMaterial: satelliteOrbitMaterial, labelObject: satelliteLabelObject, offset: nodeIndex / Math.max(1, service.nodes) * Math.PI * 2, speed: .32 + nodeIndex * .035 });
      }
      runtime.angle = runtime.angleOffset + 1.8 * runtime.speed;
      group.position.set(Math.cos(runtime.angle) * runtime.radius, Math.sin(runtime.angle * 1.4 + index) * .22, Math.sin(runtime.angle) * runtime.radius * .58);
      planets.push(runtime);
    });

    const routeRuntimes: RouteRuntime[] = [];
    const packetGeometry = new THREE.SphereGeometry(.042, 12, 12);
    routesRef.current.forEach((route, routeIndex) => {
      const source = planets.find((planet) => planet.id === route.source);
      const target = planets.find((planet) => planet.id === route.target);
      if (!source || !target) return;
      const curve = new THREE.CubicBezierCurve3(new THREE.Vector3(), new THREE.Vector3(), new THREE.Vector3(), new THREE.Vector3());
      const segments = 80;
      const positions = new Float32Array((segments + 1) * 3);
      const progress = new Float32Array(segments + 1);
      for (let index = 0; index <= segments; index++) progress[index] = index / segments;
      const geometry = new THREE.BufferGeometry();
      geometry.setAttribute('position', new THREE.BufferAttribute(positions, 3).setUsage(THREE.DynamicDrawUsage));
      geometry.setAttribute('aProgress', new THREE.BufferAttribute(progress, 1));
      const material = createRouteMaterial(planetColors[route.target] ?? '#75cfff');
      const line = new THREE.Line(geometry, material);
      line.frustumCulled = false;
      line.renderOrder = 3;
      scene.add(line);
      const packetMaterial = new THREE.MeshBasicMaterial({ color: '#ffffff' });
      const glowMaterial = new THREE.SpriteMaterial({ map: glowTexture, color: planetColors[route.target] ?? '#75cfff', transparent: true, opacity: .9, depthWrite: false, blending: THREE.AdditiveBlending });
      const packets = Array.from({ length: 4 }, (_, packetIndex) => {
        const packet = new THREE.Group();
        packet.userData.offset = packetIndex / 4 + routeIndex * .13;
        packet.add(new THREE.Mesh(packetGeometry, packetMaterial));
        const glow = new THREE.Sprite(glowMaterial);
        glow.scale.setScalar(.48);
        packet.add(glow);
        scene.add(packet);
        return packet;
      });
      routeRuntimes.push({ id: route.id, source, target, curve, line, positions, packets, packetMaterial, glowMaterial, active: .5, signature: '' });
    });

    const tooltip = document.createElement('div');
    tooltip.className = 'solar-hover-tooltip';
    const tooltipName = document.createElement('strong');
    const tooltipRole = document.createElement('span');
    const tooltipMetrics = document.createElement('small');
    tooltip.append(tooltipName, tooltipRole, tooltipMetrics);
    tooltip.hidden = true;
    element.appendChild(tooltip);

    let hoveredId: string | null = null;
    const showTooltip = (id: string, clientX: number, clientY: number) => {
      const service = servicesRef.current.find((item) => item.id === id);
      if (!service) return;
      const rect = element.getBoundingClientRect();
      tooltipName.textContent = service.name;
      tooltipRole.textContent = `${service.role} · ${service.status.toUpperCase()}`;
      tooltipMetrics.textContent = `${service.healthyNodes}/${service.nodes} 节点  ·  CPU ${service.cpu}%  ·  内存 ${service.memory}%`;
      tooltip.style.left = `${Math.max(12, Math.min(clientX - rect.left + 18, rect.width - 246))}px`;
      tooltip.style.top = `${Math.max(12, Math.min(clientY - rect.top + 18, rect.height - 92))}px`;
      tooltip.hidden = false;
    };
    planets.forEach((planet) => {
      planet.label.addEventListener('pointerenter', (event) => {
        hoveredId = planet.id;
        showTooltip(planet.id, event.clientX, event.clientY);
      });
      planet.label.addEventListener('pointermove', (event) => showTooltip(planet.id, event.clientX, event.clientY));
      planet.label.addEventListener('pointerleave', () => {
        hoveredId = null;
        tooltip.hidden = true;
      });
    });

    const raycaster = new THREE.Raycaster();
    const pointer = new THREE.Vector2();
    let pointerStart = { x: 0, y: 0 };
    const hitPlanet = (event: PointerEvent) => {
      const rect = renderer.domElement.getBoundingClientRect();
      pointer.set((event.clientX - rect.left) / rect.width * 2 - 1, -(event.clientY - rect.top) / rect.height * 2 + 1);
      raycaster.setFromCamera(pointer, camera);
      return raycaster.intersectObjects([sun, ...planetMeshes], false)[0]?.object.userData.serviceId as string | undefined;
    };
    const onPointerDown = (event: PointerEvent) => {
      element.focus({ preventScroll: true });
      pointerStart = { x: event.clientX, y: event.clientY };
    };
    const onPointerUp = (event: PointerEvent) => {
      if (Math.hypot(event.clientX - pointerStart.x, event.clientY - pointerStart.y) > 6) return;
      const id = hitPlanet(event);
      if (id === 'core') onHomeRef.current();
      else if (id) onSelectRef.current(id);
    };
    const onPointerMove = (event: PointerEvent) => {
      const id = hitPlanet(event) ?? null;
      hoveredId = id === 'core' ? null : id;
      renderer.domElement.style.cursor = id ? 'pointer' : 'grab';
      if (hoveredId) showTooltip(hoveredId, event.clientX, event.clientY);
      else tooltip.hidden = true;
    };
    const onPointerLeave = () => {
      hoveredId = null;
      tooltip.hidden = true;
    };
    renderer.domElement.addEventListener('pointerdown', onPointerDown);
    renderer.domElement.addEventListener('pointerup', onPointerUp);
    renderer.domElement.addEventListener('pointermove', onPointerMove);
    renderer.domElement.addEventListener('pointerleave', onPointerLeave);

    let needsRender = true;
    const resize = () => {
      const width = element.clientWidth;
      const height = element.clientHeight;
      if (!width || !height) return;
      camera.aspect = width / height;
      camera.updateProjectionMatrix();
      renderer.setSize(width, height);
      composer.setSize(width, height);
      labels.setSize(width, height);
      needsRender = true;
    };
    const observer = new ResizeObserver(resize);
    observer.observe(element);
    resize();

    let transition: CameraTransition | null = null;
    let transitionDirection = 1;
    const getDestination = (id: string | null) => {
      const planet = planets.find((item) => item.id === id);
      if (!planet) {
        return {
          target: defaultTarget.clone(),
          spherical: defaultSpherical.clone(),
          fov: 42,
        };
      }
      const theta = Math.atan2(planet.group.position.x, planet.group.position.z);
      const target = planet.group.position.clone().add(new THREE.Vector3(Math.cos(theta) * 1.28, 0, -Math.sin(theta) * 1.28));
      return {
        target,
        spherical: new THREE.Spherical(4.85, 1.13, theta),
        fov: 38,
      };
    };
    const beginTransition = (id: string | null) => {
      const destination = getDestination(id);
      const start = new THREE.Spherical().setFromVector3(camera.position.clone().sub(controls.target));
      const delta = Math.atan2(Math.sin(destination.spherical.theta - start.theta), Math.cos(destination.spherical.theta - start.theta));
      if (Math.abs(delta) > .08) transitionDirection = Math.sign(delta);
      const minimumArc = id ? .82 : .58;
      const theta = Math.abs(delta) < minimumArc ? start.theta + transitionDirection * minimumArc : start.theta + delta;
      destination.spherical.theta = theta;
      transition = {
        elapsed: 0,
        duration: reducedMotion && pausedRef.current ? .01 : 1.3,
        startTarget: controls.target.clone(),
        endTarget: destination.target,
        start,
        end: destination.spherical,
        startFov: camera.fov,
        endFov: destination.fov,
      };
      controls.enabled = false;
      tooltip.hidden = true;
      needsRender = true;
    };
    const onControlsStart = () => {
      if (transition) transition = null;
      tooltip.hidden = true;
    };
    controls.addEventListener('start', onControlsStart);
    let lastSelected = selectedRef.current;
    let lastReset = resetRef.current;
    if (lastSelected) beginTransition(lastSelected);

    let animation = 0;
    let warmupFrames = 3;
    let orbitTime = 1.8;
    let flowTime = 0;
    let previous = performance.now();
    const currentTarget = new THREE.Vector3();
    const relative = new THREE.Vector3();
    const routeColor = new THREE.Color();
    const animate = (now: number) => {
      const delta = Math.min(.05, (now - previous) / 1000);
      previous = now;
      if (document.hidden) {
        animation = requestAnimationFrame(animate);
        return;
      }
      const selected = selectedRef.current;
      if (selected !== lastSelected || resetRef.current !== lastReset) {
        beginTransition(selected);
        lastSelected = selected;
        lastReset = resetRef.current;
      }
      const motionRunning = !pausedRef.current;
      const reduceEffects = reducedMotion && pausedRef.current;
      controls.enableDamping = !reduceEffects;
      if (motionRunning && !selected) orbitTime += delta;
      if (motionRunning) flowTime += delta;
      let focusChanging = false;

      if (motionRunning) {
        sun.rotation.y += delta * .11;
        coreRings.rotation.z += delta * .045;
        stars.rotation.y += delta * .0015;
      }
      const coreScale = selected ? .62 : 1;
      corona.material.opacity = selected ? .2 : .4;
      outerCorona.material.opacity = selected ? .08 : .2;
      sunMaterial.emissiveIntensity = selected ? .48 : .82;
      const nextCoreScale = reduceEffects ? coreScale : THREE.MathUtils.damp(core.scale.x, coreScale, 4, delta);
      focusChanging ||= Math.abs(nextCoreScale - core.scale.x) > .001;
      core.scale.setScalar(nextCoreScale);
      coreLabel.classList.toggle('is-home', !selected);
      coreAction.textContent = selected ? '返回全域 · 0' : 'SYSTEM HOME · 0';

      planets.forEach((planet, index) => {
        const latest = servicesRef.current.find((service) => service.id === planet.id);
        const isSelected = selected === planet.id;
        const isHovered = hoveredId === planet.id;
        const nextFocus = reduceEffects ? (isSelected ? 1 : 0) : THREE.MathUtils.damp(planet.focus, isSelected ? 1 : 0, 5.5, delta);
        const nextHover = reduceEffects ? (isHovered ? 1 : 0) : THREE.MathUtils.damp(planet.hover, isHovered ? 1 : 0, 10, delta);
        focusChanging ||= Math.abs(nextFocus - planet.focus) > .001 || Math.abs(nextHover - planet.hover) > .001;
        planet.focus = nextFocus;
        planet.hover = nextHover;
        planet.angle = planet.angleOffset + orbitTime * planet.speed;
        planet.group.position.set(Math.cos(planet.angle) * planet.radius, Math.sin(planet.angle * 1.4 + index) * .22, Math.sin(planet.angle) * planet.radius * .58);
        planet.group.scale.setScalar(1 + planet.focus * .24 + planet.hover * .055);
        if (motionRunning) planet.sphere.rotation.y += delta * (.16 + index * .035);
        const dimmed = selected && !isSelected;
        planet.sphere.material.opacity = dimmed ? .09 : 1;
        planet.sphere.material.emissiveIntensity = .16 + planet.hover * .65 + planet.focus * .28;
        planet.atmosphere.material.opacity = dimmed ? .025 : .13 + planet.hover * .2 + planet.focus * .14;
        planet.orbitMaterial.opacity = dimmed ? .045 : planet.orbitOpacity + planet.hover * .3 + planet.focus * .28;
        planet.label.classList.toggle('selected', isSelected);
        planet.label.classList.toggle('hovered', isHovered);
        planet.label.style.opacity = dimmed ? '.2' : '1';
        planet.health.textContent = latest ? `${latest.healthyNodes}/${latest.nodes} ONLINE` : '';
        planet.selectionRing.visible = planet.focus > .01;
        planet.selectionMaterial.opacity = planet.focus * (.58 + Math.sin(flowTime * 2.4) * .14);
        planet.selectionRing.quaternion.copy(camera.quaternion);
        planet.selectionRing.rotateZ(flowTime * .16);
        planet.satellites.forEach((satellite, nodeIndex) => {
          satellite.pivot.rotation.y = satellite.offset + flowTime * satellite.speed;
          satellite.orbitMaterial.opacity = isSelected ? .48 : .09;
          satellite.labelObject.visible = isSelected && planet.focus > .62;
          const online = latest ? nodeIndex < latest.healthyNodes : false;
          satellite.material.color.set(online ? '#e8f3ff' : '#596174');
          satellite.material.emissiveIntensity = online ? .65 : 0;
          satellite.material.opacity = dimmed ? .05 : 1;
        });
      });

      routeRuntimes.forEach((route) => {
        const latest = routesRef.current.find((item) => item.id === route.id);
        if (!latest) {
          route.line.visible = false;
          route.packets.forEach((packet) => { packet.visible = false; });
          return;
        }
        route.line.visible = true;
        const signature = `${latest.status}:${latest.throughput}`;
        if (signature !== route.signature) {
          route.signature = signature;
          const color = latest.status === 'failed' ? '#ff5f78' : latest.status === 'paused' ? '#d5a155' : planetColors[latest.target] ?? '#75cfff';
          routeColor.set(color);
          route.line.material.uniforms.uColor.value.copy(routeColor);
          route.line.material.uniforms.uStrength.value = latest.status === 'running' ? .7 + Math.min(1.1, Math.log10(latest.throughput + 1) * .18) : .22;
          route.glowMaterial.color.copy(routeColor);
          route.packetMaterial.color.copy(routeColor).multiplyScalar(1.5);
        }
        const isActive = selected === route.source.id || selected === route.target.id;
        const targetActive = selected ? (isActive ? 1 : .04) : .58;
        route.active = reduceEffects ? targetActive : THREE.MathUtils.damp(route.active, targetActive, 5, delta);
        route.line.material.uniforms.uActive.value = route.active;
        route.line.material.uniforms.uTime.value = latest.status === 'running' ? flowTime : 0;
        const sourcePosition = route.source.group.position;
        const targetPosition = route.target.group.position;
        tempVector.subVectors(targetPosition, sourcePosition);
        const distance = tempVector.length();
        tempVector.normalize();
        route.curve.v0.copy(sourcePosition).addScaledVector(tempVector, route.source.planetRadius * route.source.group.scale.x * 1.1);
        route.curve.v3.copy(targetPosition).addScaledVector(tempVector, -route.target.planetRadius * route.target.group.scale.x * 1.1);
        tempVectorB.set(-tempVector.z, 0, tempVector.x).normalize().multiplyScalar(Math.min(1.1, distance * .12));
        tempVectorC.copy(route.curve.v0).lerp(route.curve.v3, .34);
        route.curve.v1.copy(tempVectorC).add(tempVectorB);
        route.curve.v1.y += distance * .19 + .45;
        tempVectorC.copy(route.curve.v0).lerp(route.curve.v3, .66);
        route.curve.v2.copy(tempVectorC).add(tempVectorB);
        route.curve.v2.y += distance * .19 + .45;
        const segments = route.positions.length / 3 - 1;
        for (let index = 0; index <= segments; index++) {
          route.curve.getPoint(index / segments, tempVectorC);
          route.positions[index * 3] = tempVectorC.x;
          route.positions[index * 3 + 1] = tempVectorC.y;
          route.positions[index * 3 + 2] = tempVectorC.z;
        }
        route.line.geometry.attributes.position.needsUpdate = true;
        route.packets.forEach((packet) => {
          packet.visible = latest.status === 'running' && route.active > .08;
          const progress = (flowTime * .095 + Number(packet.userData.offset)) % 1;
          route.curve.getPoint(progress, packet.position);
          packet.scale.setScalar(.65 + route.active * .55);
        });
      });

      if (transition) {
        transition.elapsed += delta;
        const progress = Math.min(1, transition.elapsed / transition.duration);
        const eased = progress < .5 ? 4 * progress * progress * progress : 1 - Math.pow(-2 * progress + 2, 3) / 2;
        currentTarget.lerpVectors(transition.startTarget, transition.endTarget, eased);
        const radius = THREE.MathUtils.lerp(transition.start.radius, transition.end.radius, eased) + Math.sin(Math.PI * eased) * Math.min(1.6, transition.start.radius * .07);
        const phi = THREE.MathUtils.lerp(transition.start.phi, transition.end.phi, eased);
        const theta = THREE.MathUtils.lerp(transition.start.theta, transition.end.theta, eased);
        relative.setFromSphericalCoords(radius, phi, theta);
        camera.position.copy(currentTarget).add(relative);
        camera.fov = THREE.MathUtils.lerp(transition.startFov, transition.endFov, eased) + Math.sin(Math.PI * eased) * 1.1;
        camera.updateProjectionMatrix();
        controls.target.copy(currentTarget);
        camera.lookAt(currentTarget);
        needsRender = true;
        if (progress >= 1) {
          transition = null;
          controls.enabled = true;
          controls.update();
        }
      } else {
        const controlsChanged = controls.update();
        needsRender ||= controlsChanged;
      }

      if (motionRunning || needsRender || focusChanging || transition || warmupFrames > 0) {
        composer.render();
        labels.render(scene, camera);
        needsRender = false;
        warmupFrames = Math.max(0, warmupFrames - 1);
      }
      animation = requestAnimationFrame(animate);
    };
    animation = requestAnimationFrame(animate);

    return () => {
      cancelAnimationFrame(animation);
      observer.disconnect();
      controls.removeEventListener('start', onControlsStart);
      controls.dispose();
      renderer.domElement.removeEventListener('pointerdown', onPointerDown);
      renderer.domElement.removeEventListener('pointerup', onPointerUp);
      renderer.domElement.removeEventListener('pointermove', onPointerMove);
      renderer.domElement.removeEventListener('pointerleave', onPointerLeave);
      const geometries = new Set<THREE.BufferGeometry>();
      const materials = new Set<THREE.Material>();
      scene.traverse((object) => {
        if (object instanceof THREE.Mesh || object instanceof THREE.Line || object instanceof THREE.Points || object instanceof THREE.Sprite) {
          if (!(object instanceof THREE.Sprite)) geometries.add(object.geometry);
          const values = Array.isArray(object.material) ? object.material : [object.material];
          values.forEach((material) => materials.add(material));
        }
      });
      geometries.add(packetGeometry);
      geometries.forEach((geometry) => geometry.dispose());
      materials.forEach((material) => material.dispose());
      textures.forEach((texture) => texture.dispose());
      bloom.dispose();
      composer.dispose();
      renderer.dispose();
      renderer.domElement.remove();
      labels.domElement.remove();
      tooltip.remove();
    };
  }, [serviceLayout, routeLayout]);

  return <div className="solar-webgl" ref={host} tabIndex={0} aria-label="太阳系交互区：数字键 1 至 3 聚焦行星，0 返回全景">{error && <SolarSystemFallback services={services} metrics={metrics} selectedId={selectedId} onSelect={onSelect} onHome={onHome} />}</div>;
}

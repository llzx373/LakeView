import { useEffect, useRef, useState } from 'react';
import * as THREE from 'three';
import { OrbitControls } from 'three/addons/controls/OrbitControls.js';
import { CSS2DObject, CSS2DRenderer } from 'three/addons/renderers/CSS2DRenderer.js';
import { EffectComposer } from 'three/addons/postprocessing/EffectComposer.js';
import { RenderPass } from 'three/addons/postprocessing/RenderPass.js';
import { UnrealBloomPass } from 'three/addons/postprocessing/UnrealBloomPass.js';
import type { Service } from '../../types';
import type { PlanetTraffic, SolarRoute } from '../../resources';
import { getClusterNodes } from '../../resources';
import type { IOChannel, OperationalAlert, PlanetTelemetry } from '../../telemetry';
import { formatEventRate, getRingPoint, getServiceLoad, hasTelemetryGap, ringAmplitude } from '../../telemetry';
import SolarSystemFallback from './SolarSystemFallback';
import { animationProgress, cameraEase, cameraHomeDurationMs, cameraTheta, logoHomeDurationMs, minimumArcOffset, returningLogoSize } from './animationTiming';

interface TelemetryRingRuntime {
  group: THREE.Group;
  read: THREE.LineSegments<THREE.BufferGeometry, THREE.LineBasicMaterial>;
  write: THREE.LineSegments<THREE.BufferGeometry, THREE.LineBasicMaterial>;
  readPositions: Float32Array;
  writePositions: Float32Array;
  readTrackMaterial: THREE.LineBasicMaterial;
  writeTrackMaterial: THREE.LineBasicMaterial;
  readLatest: THREE.Mesh<THREE.CircleGeometry, THREE.MeshBasicMaterial>;
  writeLatest: THREE.Mesh<THREE.CircleGeometry, THREE.MeshBasicMaterial>;
  signature: string;
}

interface VisitorShip {
  direction: 'inbound' | 'outbound';
  object: THREE.Group;
  curve: THREE.CubicBezierCurve3;
  rank: number;
  offset: number;
  angle: number;
  distance: number;
  depth: number;
  bend: number;
  speed: number;
  trailOffset: number;
}

interface VisitorRuntime {
  ships: VisitorShip[];
  trails: THREE.LineSegments<THREE.BufferGeometry, THREE.LineBasicMaterial>;
  trailPositions: Float32Array;
  inboundMaterial: THREE.MeshBasicMaterial;
  outboundMaterial: THREE.MeshBasicMaterial;
  inboundGlow: THREE.SpriteMaterial;
  outboundGlow: THREE.SpriteMaterial;
}

interface SatelliteRuntime {
  mesh: THREE.Mesh<THREE.BufferGeometry, THREE.MeshStandardMaterial>;
  pivot: THREE.Group;
  material: THREE.MeshStandardMaterial;
  orbitMaterial: THREE.LineBasicMaterial;
  glow: THREE.Sprite;
  label: HTMLElement;
  labelObject: CSS2DObject;
  nodeId: string;
  name: string;
  role: string;
  offset: number;
  speed: number;
}

interface PlanetRuntime {
  id: string;
  group: THREE.Group;
  sphere: THREE.Mesh<THREE.SphereGeometry, THREE.MeshPhysicalMaterial>;
  atmosphere: THREE.Mesh<THREE.SphereGeometry, THREE.MeshBasicMaterial>;
  logo: CSS2DObject;
  logoImage: HTMLImageElement;
  logoSize: number;
  logoFrom: number;
  logoTo: number;
  radius: number;
  planetRadius: number;
  angleOffset: number;
  speed: number;
  focus: number;
  hover: number;
  angle: number;
  label: HTMLButtonElement;
  health: HTMLElement;
  loadReadout: HTMLElement;
  ioReadout: HTMLElement;
  trafficReadout: HTMLElement;
  alertBadge: HTMLElement;
  orbitMaterial: THREE.LineBasicMaterial;
  orbitOpacity: number;
  selectionRing: THREE.Group;
  selectionMaterial: THREE.MeshBasicMaterial;
  telemetry: TelemetryRingRuntime;
  visitors: VisitorRuntime;
  satellites: SatelliteRuntime[];
  alertKeys: Set<string>;
  alertSignature: string | null;
  ripple: THREE.Mesh<THREE.RingGeometry, THREE.MeshBasicMaterial>;
  rippleElapsed: number;
  loadSignature: string;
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
  arrow: THREE.Mesh<THREE.ConeGeometry, THREE.MeshBasicMaterial>;
  density: number;
  active: number;
  signature: string;
  label: HTMLElement;
  labelObject: CSS2DObject;
}

interface CameraTransition {
  startedAt: number;
  duration: number;
  home: boolean;
  startTarget: THREE.Vector3;
  endTarget: THREE.Vector3;
  start: THREE.Spherical;
  end: THREE.Spherical;
  startFov: number;
  endFov: number;
  thetaArc: number;
}

interface LogoReturn {
  startedAt: number;
  duration: number;
}

interface SolarSystemSceneProps {
  services: Service[];
  ingestThroughput: number;
  routes: SolarRoute[];
  presentation: boolean;
  telemetry: PlanetTelemetry[];
  telemetryScale: number;
  windowSeconds: number;
  traffic: PlanetTraffic[];
  alerts: OperationalAlert[];
  selectedId: string | null;
  selectedNodeId: string | null;
  paused: boolean;
  resetSignal: number;
  onSelect: (id: string) => void;
  onSelectNode: (serviceId: string, nodeId: string) => void;
  onHome: () => void;
}

const planetColors: Record<string, string> = {
  flink: '#e6526f',
  starrocks: '#3f9daf',
  rustfs: '#3978f6',
};

const defaultTarget = new THREE.Vector3(-1.15, 0, 0);
const defaultSpherical = new THREE.Spherical(19.4, 1.03, 0);
const tempVector = new THREE.Vector3();
const tempVectorB = new THREE.Vector3();
const tempVectorC = new THREE.Vector3();
const readColor = '#63dce9';
const writeColor = '#b69cff';

function randomGenerator(seed: number) {
  let value = seed;
  return () => {
    value = (value * 16807) % 2147483647;
    return (value - 1) / 2147483646;
  };
}

function orbitGeometry(radius: number, flatten = .58) {
  const points = Array.from({ length: 160 }, (_, index) => {
    const angle = index / 160 * Math.PI * 2;
    return new THREE.Vector3(Math.cos(angle) * radius, 0, Math.sin(angle) * radius * flatten);
  });
  return new THREE.BufferGeometry().setFromPoints(points);
}

function circleGeometry(radius: number) {
  const points = Array.from({ length: 160 }, (_, index) => {
    const angle = index / 160 * Math.PI * 2;
    return new THREE.Vector3(Math.cos(angle) * radius, Math.sin(angle) * radius, 0);
  });
  return new THREE.BufferGeometry().setFromPoints(points);
}

function createGlowTexture() {
  const canvas = document.createElement('canvas');
  canvas.width = 128;
  canvas.height = 128;
  const context = canvas.getContext('2d')!;
  const gradient = context.createRadialGradient(64, 64, 0, 64, 64, 64);
  gradient.addColorStop(0, 'rgba(255,255,255,.9)');
  gradient.addColorStop(.18, 'rgba(255,255,255,.55)');
  gradient.addColorStop(.5, 'rgba(255,255,255,.12)');
  gradient.addColorStop(1, 'rgba(255,255,255,0)');
  context.fillStyle = gradient;
  context.fillRect(0, 0, 128, 128);
  return new THREE.CanvasTexture(canvas);
}

function createSurfaceTexture(id: string) {
  const canvas = document.createElement('canvas');
  canvas.width = 512;
  canvas.height = 256;
  const context = canvas.getContext('2d')!;
  const image = context.createImageData(canvas.width, canvas.height);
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
      const texture = id === 'rustfs' ? terrain * .7 + cloud * .3 : id === 'starrocks' ? cloud * .7 + swirl * .3 : swirl * .65 + cloud * .35;
      const shade = Math.max(0, Math.min(1, .56 + texture * .18 + noise * .13));
      const value = id === 'sun' ? 190 + shade * 65 : 145 + shade * 100;
      image.data[index] = value;
      image.data[index + 1] = value;
      image.data[index + 2] = value;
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

function createTelemetryRing(radius: number): TelemetryRingRuntime {
  const group = new THREE.Group();
  const unit = radius / 53;
  const readRadius = 82 * unit;
  const writeRadius = 66 * unit;
  const boundary = new THREE.LineLoop(circleGeometry(96 * unit), new THREE.LineBasicMaterial({ color: '#66809f', transparent: true, opacity: .12, depthTest: false, depthWrite: false }));
  group.add(boundary);
  const readTrackMaterial = new THREE.LineBasicMaterial({ color: readColor, transparent: true, opacity: .18, depthTest: false, depthWrite: false });
  const writeTrackMaterial = new THREE.LineBasicMaterial({ color: writeColor, transparent: true, opacity: .16, depthTest: false, depthWrite: false });
  group.add(new THREE.LineLoop(circleGeometry(readRadius), readTrackMaterial));
  group.add(new THREE.LineLoop(circleGeometry(writeRadius), writeTrackMaterial));
  const tickPositions: number[] = [];
  for (let index = 0; index < 48; index++) {
    const angle = index / 48 * Math.PI * 2;
    const inner = index % 4 === 0 ? 92 : 94;
    tickPositions.push(Math.cos(angle) * inner * unit, Math.sin(angle) * inner * unit, 0, Math.cos(angle) * 97 * unit, Math.sin(angle) * 97 * unit, 0);
  }
  const tickGeometry = new THREE.BufferGeometry();
  tickGeometry.setAttribute('position', new THREE.Float32BufferAttribute(tickPositions, 3));
  group.add(new THREE.LineSegments(tickGeometry, new THREE.LineBasicMaterial({ color: '#8da2bd', transparent: true, opacity: .18, depthTest: false, depthWrite: false })));
  const readPositions = new Float32Array(149 * 6);
  const writePositions = new Float32Array(149 * 6);
  const readGeometry = new THREE.BufferGeometry();
  readGeometry.setAttribute('position', new THREE.BufferAttribute(readPositions, 3).setUsage(THREE.DynamicDrawUsage));
  readGeometry.setDrawRange(0, 0);
  const writeGeometry = new THREE.BufferGeometry();
  writeGeometry.setAttribute('position', new THREE.BufferAttribute(writePositions, 3).setUsage(THREE.DynamicDrawUsage));
  writeGeometry.setDrawRange(0, 0);
  const read = new THREE.LineSegments(readGeometry, new THREE.LineBasicMaterial({ color: readColor, transparent: true, opacity: .94, depthTest: false, depthWrite: false }));
  const write = new THREE.LineSegments(writeGeometry, new THREE.LineBasicMaterial({ color: writeColor, transparent: true, opacity: .94, depthTest: false, depthWrite: false }));
  read.renderOrder = 7;
  write.renderOrder = 7;
  group.add(read, write);
  const latestGeometry = new THREE.CircleGeometry(radius * .055, 16);
  const readLatest = new THREE.Mesh(latestGeometry, new THREE.MeshBasicMaterial({ color: '#d9fcff', transparent: true, opacity: 1, depthTest: false, depthWrite: false }));
  const writeLatest = new THREE.Mesh(latestGeometry, new THREE.MeshBasicMaterial({ color: '#eee7ff', transparent: true, opacity: 1, depthTest: false, depthWrite: false }));
  readLatest.renderOrder = 8;
  writeLatest.renderOrder = 8;
  group.add(readLatest, writeLatest);
  return { group, read, write, readPositions, writePositions, readTrackMaterial, writeTrackMaterial, readLatest, writeLatest, signature: '' };
}

function updateRingSegments(line: THREE.LineSegments<THREE.BufferGeometry, THREE.LineBasicMaterial>, positions: Float32Array, telemetry: PlanetTelemetry, channel: IOChannel, scaleMax: number, capacity: number, radius: number, direction: 1 | -1) {
  const unit = radius / 53;
  const baseRadius = (channel === 'read' ? 82 : 66) * unit;
  const amplitude = ringAmplitude * unit;
  let cursor = 0;
  for (let index = 1; index < telemetry.samples.length; index++) {
    const previous = getRingPoint(telemetry.samples, channel, index - 1, scaleMax, capacity, baseRadius, amplitude, direction);
    const current = getRingPoint(telemetry.samples, channel, index, scaleMax, capacity, baseRadius, amplitude, direction);
    if (!previous || !current || hasTelemetryGap(telemetry.samples[index - 1], telemetry.samples[index]) || cursor + 6 > positions.length) continue;
    positions[cursor++] = previous.x;
    positions[cursor++] = previous.y;
    positions[cursor++] = .01;
    positions[cursor++] = current.x;
    positions[cursor++] = current.y;
    positions[cursor++] = .01;
  }
  line.geometry.setDrawRange(0, cursor / 3);
  line.geometry.attributes.position.needsUpdate = true;
}

function createVisitorSystem(id: string, glowTexture: THREE.Texture, scene: THREE.Scene): VisitorRuntime {
  const random = randomGenerator(id === 'flink' ? 451 : id === 'starrocks' ? 551 : 651);
  const inboundMaterial = new THREE.MeshBasicMaterial({ color: '#74e7ef', transparent: true, opacity: .8, depthWrite: false });
  const outboundMaterial = new THREE.MeshBasicMaterial({ color: '#ffc88a', transparent: true, opacity: .8, depthWrite: false });
  const inboundGlow = new THREE.SpriteMaterial({ map: glowTexture, color: '#66dce8', transparent: true, opacity: .3, depthWrite: false, blending: THREE.AdditiveBlending });
  const outboundGlow = new THREE.SpriteMaterial({ map: glowTexture, color: '#ffae72', transparent: true, opacity: .26, depthWrite: false, blending: THREE.AdditiveBlending });
  const coreGeometry = new THREE.ConeGeometry(.025, .13, 5);
  const trailSegments = 3;
  const ships: VisitorShip[] = [];
  for (let index = 0; index < 16; index++) {
    const direction = index < 8 ? 'inbound' : 'outbound';
    const object = new THREE.Group();
    object.visible = false;
    object.add(new THREE.Mesh(coreGeometry, direction === 'inbound' ? inboundMaterial : outboundMaterial));
    const glow = new THREE.Sprite(direction === 'inbound' ? inboundGlow : outboundGlow);
    glow.scale.setScalar(.26);
    object.add(glow);
    scene.add(object);
    ships.push({
      direction,
      object,
      curve: new THREE.CubicBezierCurve3(new THREE.Vector3(), new THREE.Vector3(), new THREE.Vector3(), new THREE.Vector3()),
      rank: index % 8,
      offset: random(),
      angle: random() * Math.PI * 2,
      distance: 12 + random() * 7,
      depth: (random() - .5) * 7,
      bend: (random() - .5) * 4,
      speed: .07 + random() * .025,
      trailOffset: index * trailSegments * 6,
    });
  }
  const trailPositions = new Float32Array(ships.length * trailSegments * 6);
  const trailColors = new Float32Array(trailPositions.length);
  ships.forEach((ship) => {
    const color = new THREE.Color(ship.direction === 'inbound' ? '#66dce8' : '#ffae72');
    for (let segment = 0; segment < trailSegments; segment++) {
      const strength = 1 - segment / (trailSegments + 1);
      for (let vertex = 0; vertex < 2; vertex++) {
        const offset = ship.trailOffset + (segment * 2 + vertex) * 3;
        trailColors[offset] = color.r * strength;
        trailColors[offset + 1] = color.g * strength;
        trailColors[offset + 2] = color.b * strength;
      }
    }
  });
  const geometry = new THREE.BufferGeometry();
  geometry.setAttribute('position', new THREE.BufferAttribute(trailPositions, 3).setUsage(THREE.DynamicDrawUsage));
  geometry.setAttribute('color', new THREE.BufferAttribute(trailColors, 3));
  const trails = new THREE.LineSegments(geometry, new THREE.LineBasicMaterial({ vertexColors: true, transparent: true, opacity: .34, depthWrite: false, blending: THREE.AdditiveBlending }));
  trails.frustumCulled = false;
  scene.add(trails);
  return { ships, trails, trailPositions, inboundMaterial, outboundMaterial, inboundGlow, outboundGlow };
}

function createRouteMaterial(color: string) {
  return new THREE.ShaderMaterial({
    uniforms: {
      uTime: { value: 0 },
      uColor: { value: new THREE.Color(color) },
      uActive: { value: .5 },
      uStrength: { value: 1 },
      uStatus: { value: 0 },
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
      uniform float uStatus;
      varying float vProgress;
      void main() {
        if (uStatus > .5 && uStatus < 1.5 && fract(vProgress * 18.0) > .62) discard;
        if (uStatus >= 1.5 && fract(vProgress * 22.0) > .46) discard;
        float travel = fract(vProgress * 1.35 - uTime * .19);
        float pulse = pow(max(0.0, 1.0 - abs(travel - .5) * 2.0), 22.0) * (1.0 - step(.5, uStatus));
        float alpha = (.09 + uActive * .18 + pulse * uStrength) * (.48 + uActive * .52);
        gl_FragColor = vec4(uColor * (1.0 + pulse * 1.5), alpha);
      }
    `,
    transparent: true,
    depthWrite: false,
    blending: THREE.AdditiveBlending,
  });
}

export default function SolarSystemScene({ services, ingestThroughput, routes, presentation, telemetry, telemetryScale, windowSeconds, traffic, alerts, selectedId, selectedNodeId, paused, resetSignal, onSelect, onSelectNode, onHome }: SolarSystemSceneProps) {
  const host = useRef<HTMLDivElement>(null);
  const servicesRef = useRef(services);
  const routesRef = useRef(routes);
  const presentationRef = useRef(presentation);
  const telemetryRef = useRef(telemetry);
  const scaleRef = useRef(telemetryScale);
  const windowRef = useRef(windowSeconds);
  const trafficRef = useRef(traffic);
  const alertsRef = useRef(alerts);
  const selectedRef = useRef(selectedId);
  const selectedNodeRef = useRef(selectedNodeId);
  const pausedRef = useRef(paused);
  const resetRef = useRef(resetSignal);
  const onSelectRef = useRef(onSelect);
  const onSelectNodeRef = useRef(onSelectNode);
  const onHomeRef = useRef(onHome);
  const [error, setError] = useState(false);
  const serviceLayout = services.map((service) => `${service.id}:${service.nodes}`).join('|');
  const routeLayout = routes.map((route) => route.id).join('|');
  servicesRef.current = services;
  routesRef.current = routes;
  presentationRef.current = presentation;
  telemetryRef.current = telemetry;
  scaleRef.current = telemetryScale;
  windowRef.current = windowSeconds;
  trafficRef.current = traffic;
  alertsRef.current = alerts;
  selectedRef.current = selectedId;
  selectedNodeRef.current = selectedNodeId;
  pausedRef.current = paused;
  resetRef.current = resetSignal;
  onSelectRef.current = onSelect;
  onSelectNodeRef.current = onSelectNode;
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

    const motionQuery = window.matchMedia('(prefers-reduced-motion: reduce)');
    let reducedMotion = motionQuery.matches;
    const scene = new THREE.Scene();
    scene.background = new THREE.Color('#040812');
    scene.fog = new THREE.FogExp2('#050a16', .009);
    const camera = new THREE.PerspectiveCamera(42, 1, .05, 180);
    camera.position.copy(defaultTarget).add(new THREE.Vector3().setFromSpherical(defaultSpherical));
    camera.lookAt(defaultTarget);
    const overviewCamera = new THREE.PerspectiveCamera(42, 1, .05, 180);
    overviewCamera.position.copy(defaultTarget).add(new THREE.Vector3().setFromSpherical(defaultSpherical));
    overviewCamera.lookAt(defaultTarget);
    overviewCamera.updateMatrixWorld();
    renderer.setPixelRatio(Math.min(window.devicePixelRatio, 1.5));
    renderer.outputColorSpace = THREE.SRGBColorSpace;
    renderer.toneMapping = THREE.ACESFilmicToneMapping;
    renderer.toneMappingExposure = .96;
    renderer.domElement.setAttribute('aria-label', '交互式太阳系集群视图。点击行星聚焦，点击卫星展开节点详情，点击太阳返回全景。');
    element.appendChild(renderer.domElement);

    const labels = new CSS2DRenderer();
    labels.domElement.style.position = 'absolute';
    labels.domElement.style.inset = '0';
    labels.domElement.style.pointerEvents = 'none';
    element.appendChild(labels.domElement);

    const composer = new EffectComposer(renderer);
    composer.addPass(new RenderPass(scene, camera));
    const bloom = new UnrealBloomPass(new THREE.Vector2(1, 1), .28, .34, .92);
    composer.addPass(bloom);

    const controls = new OrbitControls(camera, renderer.domElement);
    controls.target.copy(defaultTarget);
    controls.enableDamping = !reducedMotion;
    controls.dampingFactor = .07;
    controls.enablePan = false;
    controls.minDistance = 3.8;
    controls.maxDistance = 27;
    controls.minPolarAngle = Math.PI * .15;
    controls.maxPolarAngle = Math.PI * .49;
    controls.rotateSpeed = .55;
    controls.zoomSpeed = .7;

    const hemiLight = new THREE.HemisphereLight(0xbfd8ff, 0x101426, 1.05);
    scene.add(hemiLight);
    const keyLight = new THREE.DirectionalLight(0xe8f4ff, 2.1);
    keyLight.position.set(-5, 9, 8);
    scene.add(keyLight);
    const rimLight = new THREE.DirectionalLight(0x8d79ff, 1.1);
    rimLight.position.set(8, 2, -6);
    scene.add(rimLight);
    const coreLight = new THREE.PointLight(0xffb74f, 20, 13, 1.7);
    scene.add(coreLight);

    const random = randomGenerator(73);
    const starPositions = new Float32Array(850 * 3);
    const starColors = new Float32Array(850 * 3);
    const starColor = new THREE.Color();
    for (let index = 0; index < 850; index++) {
      starPositions[index * 3] = (random() - .5) * 75;
      starPositions[index * 3 + 1] = (random() - .5) * 42;
      starPositions[index * 3 + 2] = (random() - .5) * 60 - 10;
      starColor.set(index % 7 === 0 ? '#9fb7ff' : index % 11 === 0 ? '#8eeeff' : '#ffffff');
      const brightness = .2 + random() * .48;
      starColors[index * 3] = starColor.r * brightness;
      starColors[index * 3 + 1] = starColor.g * brightness;
      starColors[index * 3 + 2] = starColor.b * brightness;
    }
    const starsGeometry = new THREE.BufferGeometry();
    starsGeometry.setAttribute('position', new THREE.BufferAttribute(starPositions, 3));
    starsGeometry.setAttribute('color', new THREE.BufferAttribute(starColors, 3));
    const stars = new THREE.Points(starsGeometry, new THREE.PointsMaterial({ size: .05, transparent: true, opacity: .58, vertexColors: true, depthWrite: false }));
    scene.add(stars);

    const textures = new Set<THREE.Texture>();
    const glowTexture = createGlowTexture();
    textures.add(glowTexture);
    const core = new THREE.Group();
    const sunTexture = createSurfaceTexture('sun');
    textures.add(sunTexture);
    const sunMaterial = new THREE.MeshPhysicalMaterial({ map: sunTexture, color: '#e9ae5f', emissive: '#e78c31', emissiveIntensity: .48, roughness: .82, metalness: 0 });
    const sun = new THREE.Mesh(new THREE.SphereGeometry(1.16, 56, 56), sunMaterial);
    sun.userData.serviceId = 'core';
    core.add(sun);
    const corona = new THREE.Sprite(new THREE.SpriteMaterial({ map: glowTexture, color: '#ffae42', transparent: true, opacity: .22, depthWrite: false, blending: THREE.AdditiveBlending }));
    corona.scale.setScalar(4.5);
    core.add(corona);
    const coreStatusRing = new THREE.Group();
    const coreStatusMaterials: THREE.MeshBasicMaterial[] = [];
    servicesRef.current.forEach((_, index) => {
      const material = new THREE.MeshBasicMaterial({ color: '#54d5ad', transparent: true, opacity: .55, depthTest: false, depthWrite: false });
      const segment = new THREE.Mesh(new THREE.TorusGeometry(1.48, .018, 6, 48, Math.PI * .52), material);
      segment.rotation.z = index / servicesRef.current.length * Math.PI * 2;
      coreStatusRing.add(segment);
      coreStatusMaterials.push(material);
    });
    core.add(coreStatusRing);
    scene.add(core);

    const coreLabel = document.createElement('button');
    coreLabel.className = 'solar-core-home';
    coreLabel.style.pointerEvents = 'auto';
    coreLabel.setAttribute('aria-label', '返回太阳系全景');
    const coreName = document.createElement('strong');
    coreName.textContent = 'LAKE CORE';
    const coreHealth = document.createElement('small');
    const coreAction = document.createElement('small');
    coreAction.className = 'core-action';
    coreLabel.append(coreName, coreHealth, coreAction);
    coreLabel.addEventListener('click', () => requestHome());
    const coreLabelObject = new CSS2DObject(coreLabel);
    coreLabelObject.position.set(0, -1.78, 0);
    core.add(coreLabelObject);

    const planets: PlanetRuntime[] = [];
    const planetMeshes: THREE.Mesh[] = [];
    const satelliteHitMeshes: THREE.Mesh[] = [];
    const onlineMoonGeometry = new THREE.SphereGeometry(.078, 16, 16);
    const offlineMoonGeometry = new THREE.OctahedronGeometry(.09, 0);
    const satelliteHitGeometry = new THREE.SphereGeometry(.19, 8, 8);
    const satelliteHitMaterial = new THREE.MeshBasicMaterial({ transparent: true, opacity: 0, depthWrite: false, colorWrite: false });
    servicesRef.current.forEach((service, index) => {
      const identityColor = planetColors[service.id] ?? '#6f8fe0';
      const radius = 4.1 + index * 1.85;
      const orbitOpacity = .19 - index * .02;
      const orbitMaterial = new THREE.LineBasicMaterial({ color: identityColor, transparent: true, opacity: orbitOpacity, depthWrite: false });
      const orbit = new THREE.LineLoop(orbitGeometry(radius), orbitMaterial);
      scene.add(orbit);

      const group = new THREE.Group();
      const texture = createSurfaceTexture(service.id);
      textures.add(texture);
      const material = new THREE.MeshPhysicalMaterial({ map: texture, color: '#24474d', emissive: '#249a9b', emissiveIntensity: .055, roughness: .72, metalness: .18, clearcoat: .28, clearcoatRoughness: .7, transparent: true });
      const planetRadius = .61 + Math.min(service.nodes, 6) * .018;
      const sphere = new THREE.Mesh(new THREE.SphereGeometry(planetRadius, 56, 56), material);
      sphere.userData.serviceId = service.id;
      group.add(sphere);
      planetMeshes.push(sphere);
      const atmosphere = new THREE.Mesh(new THREE.SphereGeometry(planetRadius * 1.08, 36, 36), new THREE.MeshBasicMaterial({ color: '#249a9b', transparent: true, opacity: .075, side: THREE.BackSide, depthWrite: false }));
      group.add(atmosphere);
      const logoImage = document.createElement('img');
      logoImage.className = 'solar-planet-logo';
      logoImage.src = `/logos/${service.id}.svg`;
      logoImage.alt = '';
      logoImage.draggable = false;
      const logo = new CSS2DObject(logoImage);
      group.add(logo);
      const telemetryRing = createTelemetryRing(planetRadius);
      group.add(telemetryRing.group);
      const ripple = new THREE.Mesh(new THREE.RingGeometry(planetRadius * 1.06, planetRadius * 1.1, 64), new THREE.MeshBasicMaterial({ color: '#e1466f', transparent: true, opacity: 0, side: THREE.DoubleSide, depthTest: false, depthWrite: false }));
      ripple.visible = false;
      ripple.renderOrder = 6;
      group.add(ripple);
      scene.add(group);

      const selectionMaterial = new THREE.MeshBasicMaterial({ color: '#9db3d4', transparent: true, opacity: 0, depthTest: false, depthWrite: false });
      const selectionRing = new THREE.Group();
      for (let arc = 0; arc < 4; arc++) {
        const segment = new THREE.Mesh(new THREE.TorusGeometry(planetRadius * 1.92, .009, 5, 36, Math.PI * .32), selectionMaterial);
        segment.rotation.z = arc * Math.PI / 2;
        selectionRing.add(segment);
      }
      selectionRing.visible = false;
      group.add(selectionRing);

      const label = document.createElement('button');
      label.className = `solar-planet-label ${service.id}`;
      label.style.setProperty('--planet-color', identityColor);
      label.style.pointerEvents = 'auto';
      const name = document.createElement('strong');
      name.textContent = service.name;
      const health = document.createElement('small');
      health.className = 'planet-health';
      const loadReadout = document.createElement('small');
      loadReadout.className = 'planet-load';
      const ioReadout = document.createElement('small');
      ioReadout.className = 'planet-io';
      const trafficReadout = document.createElement('small');
      trafficReadout.className = 'planet-visitors';
      const alertBadge = document.createElement('span');
      alertBadge.className = 'planet-alert-count';
      alertBadge.hidden = true;
      label.append(name, health, loadReadout, ioReadout, trafficReadout, alertBadge);
      label.addEventListener('click', () => onSelectRef.current(service.id));
      const labelObject = new CSS2DObject(label);
      labelObject.position.set(0, -planetRadius * 2.25, 0);
      group.add(labelObject);
      const visitors = createVisitorSystem(service.id, glowTexture, scene);

      const runtime: PlanetRuntime = {
        id: service.id,
        group,
        sphere,
        atmosphere,
        logo,
        logoImage,
        logoSize: 0,
        logoFrom: 0,
        logoTo: 0,
        radius,
        planetRadius,
        angleOffset: [.28, 2.42, 4.5][index % 3],
        speed: [.022, .016, .011][index % 3],
        focus: 0,
        hover: 0,
        angle: 0,
        label,
        health,
        loadReadout,
        ioReadout,
        trafficReadout,
        alertBadge,
        orbitMaterial,
        orbitOpacity,
        selectionRing,
        selectionMaterial,
        telemetry: telemetryRing,
        visitors,
        satellites: [],
        alertKeys: new Set(),
        alertSignature: null,
        ripple,
        rippleElapsed: -1,
        loadSignature: '',
      };

      getClusterNodes(service).forEach((node, nodeIndex) => {
        const satelliteRadius = 1.12 + Math.floor(nodeIndex / 3) * .22;
        const satelliteOrbitMaterial = new THREE.LineDashedMaterial({ color: '#6f8ba8', transparent: true, opacity: .12, dashSize: .045, gapSize: .055, depthWrite: false });
        const satelliteOrbit = new THREE.LineLoop(orbitGeometry(satelliteRadius, .82), satelliteOrbitMaterial);
        satelliteOrbit.computeLineDistances();
        satelliteOrbit.rotation.x = .28 + nodeIndex * .13;
        group.add(satelliteOrbit);
        const pivot = new THREE.Group();
        pivot.rotation.x = .28 + nodeIndex * .13;
        group.add(pivot);
        const moonMaterial = new THREE.MeshStandardMaterial({ color: '#68d9bb', emissive: '#2c7b70', emissiveIntensity: .25, roughness: .46, metalness: .12, transparent: true });
        const moon = new THREE.Mesh(node.online ? onlineMoonGeometry : offlineMoonGeometry, moonMaterial);
        moon.position.set(satelliteRadius, 0, 0);
        pivot.add(moon);
        const moonGlow = new THREE.Sprite(new THREE.SpriteMaterial({ map: glowTexture, color: '#68d9bb', transparent: true, opacity: .22, depthWrite: false, blending: THREE.AdditiveBlending }));
        moonGlow.scale.setScalar(.36);
        moon.add(moonGlow);
        const hitArea = new THREE.Mesh(satelliteHitGeometry, satelliteHitMaterial);
        hitArea.userData.serviceId = service.id;
        hitArea.userData.nodeId = node.id;
        moon.add(hitArea);
        satelliteHitMeshes.push(hitArea);
        const satelliteLabel = document.createElement('button');
        satelliteLabel.className = 'solar-satellite-label';
        satelliteLabel.style.pointerEvents = 'auto';
        satelliteLabel.setAttribute('aria-label', `查看节点 ${node.name} 详情`);
        satelliteLabel.textContent = `${node.role} · ${node.online ? 'ONLINE' : 'OFFLINE'}`;
        satelliteLabel.addEventListener('click', () => onSelectNodeRef.current(service.id, node.id));
        const satelliteLabelObject = new CSS2DObject(satelliteLabel);
        satelliteLabelObject.visible = false;
        satelliteLabelObject.position.set(0, .18, 0);
        moon.add(satelliteLabelObject);
        runtime.satellites.push({ mesh: moon, pivot, material: moonMaterial, orbitMaterial: satelliteOrbitMaterial, glow: moonGlow, label: satelliteLabel, labelObject: satelliteLabelObject, nodeId: node.id, name: node.name, role: node.role, offset: nodeIndex / Math.max(1, service.nodes) * Math.PI * 2, speed: .26 + nodeIndex * .025 });
      });
      runtime.angle = runtime.angleOffset + 1.8 * runtime.speed;
      group.position.set(Math.cos(runtime.angle) * runtime.radius, Math.sin(runtime.angle * 1.4 + index) * .22, Math.sin(runtime.angle) * runtime.radius * .58);
      planets.push(runtime);
    });

    const routeRuntimes: RouteRuntime[] = [];
    const packetGeometry = new THREE.SphereGeometry(.03, 9, 9);
    const arrowGeometry = new THREE.ConeGeometry(.05, .17, 6);
    routesRef.current.forEach((route) => {
      const source = planets.find((planet) => planet.id === route.source);
      const target = planets.find((planet) => planet.id === route.target);
      if (!source || !target) return;
      const curve = new THREE.CubicBezierCurve3(new THREE.Vector3(), new THREE.Vector3(), new THREE.Vector3(), new THREE.Vector3());
      const segments = 96;
      const positions = new Float32Array((segments + 1) * 3);
      const progress = new Float32Array(segments + 1);
      for (let index = 0; index <= segments; index++) progress[index] = index / segments;
      const geometry = new THREE.BufferGeometry();
      geometry.setAttribute('position', new THREE.BufferAttribute(positions, 3).setUsage(THREE.DynamicDrawUsage));
      geometry.setAttribute('aProgress', new THREE.BufferAttribute(progress, 1));
      const routeTint = route.kind === 'ingest' ? '#68cddd' : '#a994f4';
      const material = createRouteMaterial(routeTint);
      const line = new THREE.Line(geometry, material);
      line.frustumCulled = false;
      scene.add(line);
      const packetMaterial = new THREE.MeshBasicMaterial({ color: routeTint });
      const glowMaterial = new THREE.SpriteMaterial({ map: glowTexture, color: routeTint, transparent: true, opacity: .5, depthWrite: false, blending: THREE.AdditiveBlending });
      const packets = Array.from({ length: 12 }, (_, packetIndex) => {
        const packet = new THREE.Group();
        packet.userData.offset = packetIndex / 12;
        packet.add(new THREE.Mesh(packetGeometry, packetMaterial));
        const glow = new THREE.Sprite(glowMaterial);
        glow.scale.setScalar(.25);
        packet.add(glow);
        scene.add(packet);
        return packet;
      });
      const arrow = new THREE.Mesh(arrowGeometry, new THREE.MeshBasicMaterial({ color: routeTint, transparent: true, opacity: .7, depthWrite: false }));
      arrow.visible = route.kind === 'catalog';
      scene.add(arrow);
      const routeLabel = document.createElement('span');
      routeLabel.className = `solar-route-label ${route.status}`;
      const routeLabelObject = new CSS2DObject(routeLabel);
      routeLabelObject.visible = false;
      scene.add(routeLabelObject);
      routeRuntimes.push({ id: route.id, source, target, curve, line, positions, packets, packetMaterial, glowMaterial, arrow, density: 3, active: .5, signature: '', label: routeLabel, labelObject: routeLabelObject });
    });

    const tooltip = document.createElement('div');
    tooltip.className = 'solar-hover-tooltip';
    const tooltipName = document.createElement('strong');
    const tooltipRole = document.createElement('span');
    const tooltipMetrics = document.createElement('small');
    const tooltipIO = document.createElement('small');
    const tooltipHint = document.createElement('small');
    tooltipHint.className = 'tooltip-hint';
    tooltip.append(tooltipName, tooltipRole, tooltipMetrics, tooltipIO, tooltipHint);
    tooltip.hidden = true;
    element.appendChild(tooltip);
    const debugPanel = new URLSearchParams(window.location.search).get('debug') === 'animation' ? document.createElement('pre') : null;
    if (debugPanel) {
      debugPanel.className = 'solar-animation-debug';
      debugPanel.setAttribute('aria-label', '动画性能诊断');
      element.appendChild(debugPanel);
    }

    let hoveredId: string | null = null;
    const showTooltip = (id: string, clientX: number, clientY: number) => {
      const service = servicesRef.current.find((item) => item.id === id);
      if (!service) return;
      const rect = element.getBoundingClientRect();
      const load = getServiceLoad(service);
      const current = telemetryRef.current.find((item) => item.id === id);
      tooltipName.textContent = service.name;
      tooltipRole.textContent = `${service.role} · ${service.status.toUpperCase()}`;
      tooltipMetrics.textContent = `${service.healthyNodes}/${service.nodes} 节点 · CPU ${service.cpu}% · 内存 ${service.memory}%`;
      tooltipIO.textContent = `R ${formatEventRate(current?.read ?? null)} · W ${formatEventRate(current?.write ?? null)}`;
      tooltipHint.textContent = `${load.label} · 链路推导 I/O · 点击查看详情`;
      tooltip.style.left = `${Math.max(12, Math.min(clientX - rect.left + 18, rect.width - 276))}px`;
      tooltip.style.top = `${Math.max(12, Math.min(clientY - rect.top + 18, rect.height - 132))}px`;
      tooltip.hidden = false;
    };
    const showNodeTooltip = (serviceId: string, nodeId: string, clientX: number, clientY: number) => {
      const service = servicesRef.current.find((item) => item.id === serviceId);
      const node = service ? getClusterNodes(service).find((item) => item.id === nodeId) : null;
      if (!service || !node) return;
      const rect = element.getBoundingClientRect();
      tooltipName.textContent = node.name;
      tooltipRole.textContent = `${node.role} · ${node.online ? 'ONLINE' : 'OFFLINE'}`;
      tooltipMetrics.textContent = `${service.name} · Podman · ${service.endpoint}`;
      tooltipIO.textContent = '节点级 CPU / 内存 / 延迟未接入';
      tooltipHint.textContent = '点击展开该节点详情';
      tooltip.style.left = `${Math.max(12, Math.min(clientX - rect.left + 18, rect.width - 276))}px`;
      tooltip.style.top = `${Math.max(12, Math.min(clientY - rect.top + 18, rect.height - 132))}px`;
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
    planets.forEach((planet) => planet.satellites.forEach((satellite) => {
      satellite.label.addEventListener('pointerenter', (event) => showNodeTooltip(planet.id, satellite.nodeId, event.clientX, event.clientY));
      satellite.label.addEventListener('pointermove', (event) => showNodeTooltip(planet.id, satellite.nodeId, event.clientX, event.clientY));
      satellite.label.addEventListener('pointerleave', () => { tooltip.hidden = true; });
    }));

    const raycaster = new THREE.Raycaster();
    const pointer = new THREE.Vector2();
    let pointerStart = { x: 0, y: 0 };
    const hitTarget = (event: PointerEvent) => {
      const rect = renderer.domElement.getBoundingClientRect();
      pointer.set((event.clientX - rect.left) / rect.width * 2 - 1, -(event.clientY - rect.top) / rect.height * 2 + 1);
      raycaster.setFromCamera(pointer, camera);
      const data = raycaster.intersectObjects([sun, ...planetMeshes, ...satelliteHitMeshes], false)[0]?.object.userData;
      return data ? { serviceId: data.serviceId as string, nodeId: data.nodeId as string | undefined } : null;
    };
    const onPointerDown = (event: PointerEvent) => {
      element.focus({ preventScroll: true });
      pointerStart = { x: event.clientX, y: event.clientY };
      renderer.domElement.style.cursor = 'grabbing';
    };
    const onPointerUp = (event: PointerEvent) => {
      renderer.domElement.style.cursor = 'grab';
      if (Math.hypot(event.clientX - pointerStart.x, event.clientY - pointerStart.y) > 6) return;
      const target = hitTarget(event);
      if (target?.serviceId === 'core') requestHome();
      else if (target?.nodeId) onSelectNodeRef.current(target.serviceId, target.nodeId);
      else if (target) onSelectRef.current(target.serviceId);
    };
    const onPointerMove = (event: PointerEvent) => {
      const target = hitTarget(event);
      hoveredId = target?.serviceId === 'core' ? null : target?.serviceId ?? null;
      renderer.domElement.style.cursor = target ? 'pointer' : 'grab';
      if (target?.nodeId) showNodeTooltip(target.serviceId, target.nodeId, event.clientX, event.clientY);
      else if (hoveredId) showTooltip(hoveredId, event.clientX, event.clientY);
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
    let logoReturn: LogoReturn | null = null;
    let transitionDirection = 1;
    let lastCameraDuration: number | null = null;
    let lastLogoDuration: number | null = null;
    const getOverviewLogoSize = (planet: PlanetRuntime) => {
      tempVectorB.setFromMatrixPosition(planet.logo.matrixWorld).applyMatrix4(overviewCamera.matrixWorldInverse);
      const depth = Math.max(.1, -tempVectorB.z);
      const pixelsPerUnit = element.clientHeight / (2 * Math.tan(THREE.MathUtils.degToRad(overviewCamera.fov / 2)) * depth);
      const presenting = presentationRef.current;
      return THREE.MathUtils.clamp(planet.planetRadius * (presenting ? 1.2 : 1.12) * (1 + planet.hover * .035) * pixelsPerUnit, 24, presenting ? 96 : 88);
    };
    const startLogoReturn = () => {
      const now = performance.now();
      scene.updateMatrixWorld();
      planets.forEach((planet) => {
        planet.logoFrom = planet.logoSize || parseFloat(planet.logoImage.style.width) || 24;
        planet.logoTo = getOverviewLogoSize(planet);
      });
      logoReturn = { startedAt: now, duration: reducedMotion && pausedRef.current ? 0 : logoHomeDurationMs };
      performance.mark('lakeview:home-request');
      window.dispatchEvent(new CustomEvent('lakeview:home-start', { detail: { startedAt: now } }));
      needsRender = true;
    };
    const getDestination = (id: string | null) => {
      const planet = planets.find((item) => item.id === id);
      if (!planet) return { target: defaultTarget.clone(), spherical: defaultSpherical.clone(), fov: 42 };
      const theta = Math.atan2(planet.group.position.x, planet.group.position.z);
      const target = planet.group.position.clone().add(new THREE.Vector3(Math.cos(theta) * 1.32, 0, -Math.sin(theta) * 1.32));
      return { target, spherical: new THREE.Spherical(5.35, 1.13, theta), fov: 39 };
    };
    const beginTransition = (id: string | null) => {
      if (id) logoReturn = null;
      else if (!logoReturn) startLogoReturn();
      const destination = getDestination(id);
      const start = new THREE.Spherical().setFromVector3(camera.position.clone().sub(controls.target));
      const delta = Math.atan2(Math.sin(destination.spherical.theta - start.theta), Math.cos(destination.spherical.theta - start.theta));
      if (Math.abs(delta) > .08) transitionDirection = Math.sign(delta);
      const minimumArc = id ? .82 : .58;
      const thetaArc = minimumArcOffset(start.theta, destination.spherical.theta, transitionDirection, minimumArc);
      transition = {
        startedAt: performance.now(),
        duration: reducedMotion && pausedRef.current ? .01 : cameraHomeDurationMs / 1000,
        home: !id,
        startTarget: controls.target.clone(),
        endTarget: destination.target,
        start,
        end: destination.spherical,
        startFov: camera.fov,
        endFov: destination.fov,
        thetaArc,
      };
      controls.enabled = false;
      tooltip.hidden = true;
      needsRender = true;
    };
    const requestHome = () => {
      if (!logoReturn) startLogoReturn();
      beginTransition(null);
      onHomeRef.current();
    };
    const onControlsStart = () => {
      if (transition) transition = null;
      controls.enabled = true;
      tooltip.hidden = true;
    };
    controls.addEventListener('start', onControlsStart);
    const onMotionChange = (event: MediaQueryListEvent) => {
      reducedMotion = event.matches;
      controls.enableDamping = !reducedMotion;
      needsRender = true;
    };
    motionQuery.addEventListener('change', onMotionChange);
    const onContextLost = (event: Event) => {
      event.preventDefault();
      setError(true);
    };
    const onContextRestored = () => {
      setError(false);
      needsRender = true;
    };
    renderer.domElement.addEventListener('webglcontextlost', onContextLost);
    renderer.domElement.addEventListener('webglcontextrestored', onContextRestored);
    let lastSelected = selectedRef.current;
    let lastSelectedNode = selectedNodeRef.current;
    let lastReset = resetRef.current;
    if (lastSelected) beginTransition(lastSelected);

    let animation = 0;
    let warmupFrames = 3;
    let orbitTime = 1.8;
    let flowTime = 0;
    let previous = performance.now();
    let lastDataSignature = '';
    let lastDebugAt = 0;
    const currentTarget = new THREE.Vector3();
    const relative = new THREE.Vector3();
    const routeColor = new THREE.Color();
    const loadColor = new THREE.Color();
    const bodyColor = new THREE.Color();
    const visitorRight = new THREE.Vector3();
    const visitorUp = new THREE.Vector3();
    const visitorForward = new THREE.Vector3();
    const visitorStart = new THREE.Vector3();
    const visitorEnd = new THREE.Vector3();
    const visitorRadial = new THREE.Vector3();
    const visitorControl = new THREE.Vector3();
    const visitorTangent = new THREE.Vector3();
    const visitorPointA = new THREE.Vector3();
    const visitorPointB = new THREE.Vector3();
    const visitorAxis = new THREE.Vector3(0, 1, 0);

    const updateVisitors = (planet: PlanetRuntime, selected: string | null) => {
      const current = trafficRef.current.find((item) => item.id === planet.id);
      const inbound = current?.inboundShips ?? 0;
      const outbound = current?.outboundShips ?? 0;
      const inboundRate = current?.inboundThroughput ?? 0;
      const outboundRate = current?.outboundThroughput ?? 0;
      planet.trafficReadout.textContent = inboundRate + outboundRate > 0 ? `EXT ↓${formatEventRate(inboundRate, false)} ↑${formatEventRate(outboundRate, false)} · SAMPLED` : 'EXT · NO DIRECT TRAFFIC';
      const isSelected = selected === planet.id;
      const dimmed = Boolean(selected && !isSelected);
      const presenting = presentationRef.current;
      planet.visitors.inboundMaterial.opacity = dimmed ? 0 : presenting ? .95 : .8;
      planet.visitors.outboundMaterial.opacity = dimmed ? 0 : presenting ? .95 : .8;
      planet.visitors.inboundGlow.opacity = dimmed ? 0 : presenting ? .42 : .3;
      planet.visitors.outboundGlow.opacity = dimmed ? 0 : presenting ? .38 : .26;
      planet.visitors.trails.material.opacity = selected ? (isSelected ? (presenting ? .52 : .4) : 0) : presenting ? .42 : .3;
      planet.visitors.trails.visible = inbound + outbound > 0 && !dimmed;
      camera.updateMatrixWorld();
      visitorRight.setFromMatrixColumn(camera.matrixWorld, 0).normalize();
      visitorUp.setFromMatrixColumn(camera.matrixWorld, 1).normalize();
      camera.getWorldDirection(visitorForward);
      planet.visitors.ships.forEach((ship) => {
        const visits = ship.direction === 'inbound' ? inbound : outbound;
        const active = ship.rank < visits && !dimmed;
        ship.object.visible = active;
        if (!active) {
          for (let segment = 0; segment < 3; segment++) {
            for (let vertex = 0; vertex < 2; vertex++) planet.group.position.toArray(planet.visitors.trailPositions, ship.trailOffset + (segment * 2 + vertex) * 3);
          }
          return;
        }
        visitorStart.copy(planet.group.position).addScaledVector(visitorRight, Math.cos(ship.angle) * ship.distance).addScaledVector(visitorUp, Math.sin(ship.angle) * ship.distance * .78).addScaledVector(visitorForward, ship.depth);
        visitorRadial.subVectors(visitorStart, planet.group.position).normalize();
        visitorEnd.copy(planet.group.position).addScaledVector(visitorRadial, planet.planetRadius * planet.group.scale.x * 1.7);
        ship.curve.v0.copy(visitorStart);
        visitorControl.copy(visitorStart).lerp(visitorEnd, .32).addScaledVector(visitorUp, ship.bend);
        ship.curve.v1.copy(visitorControl);
        visitorControl.copy(visitorStart).lerp(visitorEnd, .72).addScaledVector(visitorRight, -ship.bend * .42);
        ship.curve.v2.copy(visitorControl);
        ship.curve.v3.copy(visitorEnd);
        const cycle = (flowTime * ship.speed + ship.offset) % 1;
        const progress = ship.direction === 'inbound' ? cycle : 1 - cycle;
        ship.curve.getPoint(progress, ship.object.position);
        ship.curve.getTangent(progress, visitorTangent).normalize();
        if (ship.direction === 'outbound') visitorTangent.negate();
        ship.object.quaternion.setFromUnitVectors(visitorAxis, visitorTangent);
        const fade = Math.pow(Math.sin(Math.PI * cycle), .42);
        ship.object.scale.setScalar((.55 + cycle * .5) * fade);
        for (let segment = 0; segment < 3; segment++) {
          const trailDirection = ship.direction === 'inbound' ? -1 : 1;
          const progressA = THREE.MathUtils.clamp(progress + trailDirection * segment * .014, 0, 1);
          const progressB = THREE.MathUtils.clamp(progress + trailDirection * (segment + 1) * .014, 0, 1);
          ship.curve.getPoint(progressA, visitorPointA);
          ship.curve.getPoint(progressB, visitorPointB);
          visitorPointA.toArray(planet.visitors.trailPositions, ship.trailOffset + segment * 6);
          visitorPointB.toArray(planet.visitors.trailPositions, ship.trailOffset + segment * 6 + 3);
        }
      });
      planet.visitors.trails.geometry.attributes.position.needsUpdate = true;
    };

    const animate = (now: number) => {
      const frameMs = Math.max(0, now - previous);
      const delta = Math.min(.05, frameMs / 1000);
      previous = now;
      if (document.hidden) {
        animation = requestAnimationFrame(animate);
        return;
      }
      const selected = selectedRef.current;
      const selectedNode = selectedNodeRef.current;
      const presenting = presentationRef.current;
      (scene.background as THREE.Color).set(presenting ? '#08172e' : '#040812');
      (scene.fog as THREE.FogExp2).color.set(presenting ? '#0a1930' : '#050a16');
      renderer.toneMappingExposure = presenting ? 1.12 : .96;
      bloom.strength = presenting ? .42 : .28;
      hemiLight.intensity = presenting ? 1.32 : 1.05;
      keyLight.intensity = presenting ? 3 : 2.1;
      rimLight.intensity = presenting ? 1.8 : 1.1;
      coreLight.intensity = presenting ? 26 : 20;
      stars.material.opacity = presenting ? .76 : .58;
      if (selected !== lastSelected || resetRef.current !== lastReset) {
        if (selected !== null || !transition?.home) beginTransition(selected);
        lastSelected = selected;
        lastReset = resetRef.current;
      }
      if (selectedNode !== lastSelectedNode) {
        lastSelectedNode = selectedNode;
        tooltip.hidden = true;
        needsRender = true;
      }
      const motionRunning = !pausedRef.current;
      const reduceEffects = reducedMotion && pausedRef.current;
      controls.enableDamping = !reduceEffects;
      if (motionRunning && !selected) orbitTime += delta;
      if (motionRunning) flowTime += delta;
      let focusChanging = false;
      const dataSignature = `${telemetryRef.current.map((planet) => `${planet.id}:${planet.timestamp}:${planet.samples.length}`).join('|')}·${servicesRef.current.map((service) => `${service.id}:${service.status}:${service.cpu}:${service.memory}:${service.healthyNodes}`).join('|')}·${alertsRef.current.map((alert) => alert.id).join('|')}·${scaleRef.current}:${windowRef.current}:${presenting}`;
      if (dataSignature !== lastDataSignature) {
        lastDataSignature = dataSignature;
        needsRender = true;
      }

      if (motionRunning) {
        sun.rotation.y += delta * .09;
        stars.rotation.y += delta * .001;
      }
      const coreScale = selected ? .68 : 1;
      corona.material.opacity = selected ? (presenting ? .16 : .1) : presenting ? .32 : .22;
      sunMaterial.emissiveIntensity = selected ? (presenting ? .38 : .28) : presenting ? .62 : .48;
      const nextCoreScale = reduceEffects ? coreScale : THREE.MathUtils.damp(core.scale.x, coreScale, 4, delta);
      focusChanging ||= Math.abs(nextCoreScale - core.scale.x) > .001;
      core.scale.setScalar(nextCoreScale);
      coreStatusRing.quaternion.copy(camera.quaternion);
      coreStatusRing.rotateZ(flowTime * .025);
      const healthy = servicesRef.current.filter((service) => service.status === 'healthy').length;
      coreHealth.textContent = `${healthy}/${servicesRef.current.length} HEALTHY · ${alertsRef.current.length} ALERTS`;
      coreAction.textContent = selected ? '返回全域 · 0' : `${routesRef.current.filter((route) => route.status === 'running' && route.throughput > 0).length} ACTIVE ROUTES · 0`;
      coreLabel.classList.toggle('is-home', !selected);
      coreLabelObject.visible = !selected;
      coreStatusMaterials.forEach((material, index) => {
        const status = servicesRef.current[index]?.status ?? 'offline';
        material.color.set(status === 'healthy' ? '#54d5ad' : status === 'degraded' ? '#e6ad55' : '#e1466f');
      });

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
        planet.group.scale.setScalar(1 + planet.focus * .12 + planet.hover * .035);
        if (motionRunning) planet.sphere.rotation.y += delta * (.13 + index * .025);
        const dimmed = Boolean(selected && !isSelected);
        if (latest) {
          const load = getServiceLoad(latest);
          const loadSignature = `${load.band}:${load.value}:${load.dominant}:${presenting}`;
          if (loadSignature !== planet.loadSignature) {
            planet.loadSignature = loadSignature;
            loadColor.set(load.color);
            if (presenting) loadColor.offsetHSL(0, .035, .055);
            bodyColor.set(presenting ? '#1a2942' : '#111a29').lerp(loadColor, latest.status === 'offline' ? .18 : presenting ? .58 + load.value / 100 * .16 : .42 + load.value / 100 * .18);
            planet.sphere.material.color.copy(bodyColor);
            planet.sphere.material.emissive.copy(loadColor);
            planet.sphere.material.roughness = presenting ? .58 : .72;
            planet.sphere.material.clearcoat = presenting ? .48 : .28;
            planet.atmosphere.material.color.copy(loadColor);
            planet.label.style.setProperty('--load-color', load.color);
          }
          planet.health.textContent = `${latest.healthyNodes}/${latest.nodes} NODES · ${latest.status.toUpperCase()}`;
          planet.loadReadout.textContent = load.label;
          planet.label.classList.toggle('offline', latest.status === 'offline');
        }
        const currentTelemetry = telemetryRef.current.find((item) => item.id === planet.id);
        if (currentTelemetry) {
          const capacity = Math.max(1, Math.round(windowRef.current / 2));
          const signature = `${currentTelemetry.timestamp}:${currentTelemetry.samples.length}:${scaleRef.current}:${windowRef.current}`;
          if (signature !== planet.telemetry.signature) {
            planet.telemetry.signature = signature;
            updateRingSegments(planet.telemetry.read, planet.telemetry.readPositions, currentTelemetry, 'read', scaleRef.current, capacity, planet.planetRadius, 1);
            updateRingSegments(planet.telemetry.write, planet.telemetry.writePositions, currentTelemetry, 'write', scaleRef.current, capacity, planet.planetRadius, -1);
            const unit = planet.planetRadius / 53;
            const readPoint = getRingPoint(currentTelemetry.samples, 'read', currentTelemetry.samples.length - 1, scaleRef.current, capacity, 82 * unit, ringAmplitude * unit, 1);
            const writePoint = getRingPoint(currentTelemetry.samples, 'write', currentTelemetry.samples.length - 1, scaleRef.current, capacity, 66 * unit, ringAmplitude * unit, -1);
            planet.telemetry.readLatest.visible = Boolean(readPoint);
            planet.telemetry.writeLatest.visible = Boolean(writePoint);
            if (readPoint) planet.telemetry.readLatest.position.set(readPoint.x, readPoint.y, .02);
            if (writePoint) planet.telemetry.writeLatest.position.set(writePoint.x, writePoint.y, .02);
            planet.telemetry.readTrackMaterial.opacity = currentTelemetry.read === null ? .055 : .18;
            planet.telemetry.writeTrackMaterial.opacity = currentTelemetry.write === null ? .055 : .16;
            planet.telemetry.readTrackMaterial.userData.baseOpacity = planet.telemetry.readTrackMaterial.opacity;
            planet.telemetry.writeTrackMaterial.userData.baseOpacity = planet.telemetry.writeTrackMaterial.opacity;
          }
          planet.ioReadout.textContent = `R ${formatEventRate(currentTelemetry.read, false)} · W ${formatEventRate(currentTelemetry.write, false)} EVT/S`;
        }
        planet.telemetry.readLatest.material.opacity = dimmed ? .12 : 1;
        planet.telemetry.writeLatest.material.opacity = dimmed ? .12 : 1;
        planet.telemetry.readLatest.scale.setScalar(presenting ? 1.22 : 1);
        planet.telemetry.writeLatest.scale.setScalar(presenting ? 1.22 : 1);
        planet.telemetry.group.quaternion.copy(camera.quaternion);
        planet.telemetry.group.children.forEach((child) => {
          if (child instanceof THREE.Line || child instanceof THREE.LineSegments) {
            const materials = Array.isArray(child.material) ? child.material : [child.material];
            materials.forEach((material) => { material.opacity = Math.min(1, (material.userData.baseOpacity ??= material.opacity) * (presenting ? 1.35 : 1)) * (dimmed ? .12 : 1); });
          }
        });
        planet.sphere.material.opacity = dimmed ? .12 : 1;
        planet.sphere.material.emissiveIntensity = dimmed ? .01 : presenting ? .09 + planet.hover * .08 + planet.focus * .04 : .045 + planet.hover * .06 + planet.focus * .025;
        planet.atmosphere.material.opacity = dimmed ? .012 : presenting ? .12 + planet.hover * .07 + planet.focus * .045 : .065 + planet.hover * .06 + planet.focus * .035;
        planet.logoImage.style.opacity = dimmed ? '.12' : '1';
        planet.orbitMaterial.opacity = dimmed ? .035 : (planet.orbitOpacity + planet.hover * .18 + planet.focus * .2) * (presenting ? 1.35 : 1);
        planet.label.classList.toggle('selected', isSelected);
        planet.label.classList.toggle('hovered', isHovered);
        planet.label.style.opacity = dimmed ? '.16' : '1';
        planet.label.style.visibility = isSelected ? 'hidden' : 'visible';
        planet.selectionRing.visible = planet.focus > .01;
        planet.selectionMaterial.opacity = planet.focus * .46;
        planet.selectionRing.quaternion.copy(camera.quaternion);
        planet.selectionRing.rotateZ(flowTime * .1);

        const currentAlerts = alertsRef.current.filter((alert) => alert.serviceIds.includes(planet.id));
        const keys = new Set(currentAlerts.map((alert) => alert.id));
        const signature = [...keys].sort().join('|');
        if (signature !== planet.alertSignature) {
          const isNew = [...keys].some((key) => !planet.alertKeys.has(key));
          if (planet.alertSignature !== null && isNew && !reducedMotion) planet.rippleElapsed = 0;
          planet.alertKeys = keys;
          planet.alertSignature = signature;
          planet.alertBadge.hidden = currentAlerts.length === 0;
          planet.alertBadge.textContent = currentAlerts.length ? `! ${currentAlerts.length}` : '';
          planet.label.classList.toggle('has-alert', currentAlerts.length > 0);
          planet.ripple.material.color.set(currentAlerts.some((alert) => alert.severity === 'critical') ? '#e1466f' : '#e6ad55');
          if (latest) planet.label.setAttribute('aria-label', `聚焦 ${latest.name}，${getServiceLoad(latest).label}，${currentAlerts.length} 个活动异常`);
        }
        if (planet.rippleElapsed >= 0 && motionRunning) planet.rippleElapsed += delta;
        if (planet.rippleElapsed >= 0) {
          const progress = planet.rippleElapsed / 1.15;
          planet.ripple.visible = progress < 1 && motionRunning;
          planet.ripple.scale.setScalar(1 + progress * 1.15);
          planet.ripple.material.opacity = Math.max(0, (1 - progress) * .58);
          planet.ripple.quaternion.copy(camera.quaternion);
        } else {
          planet.ripple.visible = false;
        }

        updateVisitors(planet, selected);
        planet.satellites.forEach((satellite, nodeIndex) => {
          const isNodeSelected = isSelected && selectedNode === satellite.nodeId;
          satellite.pivot.rotation.y = satellite.offset + flowTime * satellite.speed;
          satellite.orbitMaterial.opacity = isSelected ? (presenting ? .44 : .32) : presenting ? .12 : .075;
          satellite.labelObject.visible = isSelected && planet.focus > .62;
          const online = latest ? nodeIndex < latest.healthyNodes : false;
          satellite.mesh.geometry = online ? onlineMoonGeometry : offlineMoonGeometry;
          satellite.mesh.scale.setScalar(isNodeSelected ? 1.65 : 1);
          satellite.material.color.set(isNodeSelected ? '#d8f7ff' : online ? '#68d9bb' : '#5f6878');
          satellite.material.emissive.set(isNodeSelected ? '#63dce9' : online ? '#2c7b70' : '#000000');
          satellite.material.emissiveIntensity = isNodeSelected ? .85 : online ? (presenting ? .45 : .25) : 0;
          satellite.material.opacity = dimmed ? .06 : online ? 1 : .52;
          satellite.glow.visible = (online || isNodeSelected) && !dimmed;
          satellite.glow.material.opacity = isNodeSelected ? .65 : .22;
          satellite.label.classList.toggle('offline', !online);
          satellite.label.classList.toggle('selected', isNodeSelected);
          satellite.label.textContent = `${satellite.role} · ${online ? 'ONLINE' : 'OFFLINE'}${isNodeSelected ? ' · SELECTED' : ''}`;
        });
      });

      routeRuntimes.forEach((route) => {
        const latest = routesRef.current.find((item) => item.id === route.id);
        if (!latest) {
          route.line.visible = false;
          route.labelObject.visible = false;
          route.arrow.visible = false;
          route.packets.forEach((packet) => { packet.visible = false; });
          return;
        }
        route.line.visible = true;
        const flowing = latest.throughput > 0;
        const catalog = latest.kind === 'catalog';
        const unobserved = latest.verification === 'not-observed';
        const signature = `${latest.status}:${latest.throughput}:${latest.verification}:${selected}`;
        if (signature !== route.signature) {
          route.signature = signature;
          const color = unobserved ? '#7e769b' : latest.status === 'failed' ? '#ef6079' : latest.status === 'paused' ? '#d4a157' : latest.kind === 'ingest' ? '#68cddd' : '#b89cff';
          routeColor.set(color);
          route.density = Math.max(2, Math.min(route.packets.length, Math.round(Math.log10(latest.throughput + 1) * 2.7)));
          route.line.material.uniforms.uColor.value.copy(routeColor);
          route.line.material.uniforms.uStrength.value = flowing ? .35 + Math.min(.75, Math.log10(latest.throughput + 1) * .14) : catalog ? .18 : .12;
          route.line.material.uniforms.uStatus.value = latest.status === 'failed' ? 2 : latest.status === 'paused' || unobserved ? 1 : 0;
          route.glowMaterial.color.copy(routeColor);
          route.packetMaterial.color.copy(routeColor);
          route.arrow.material.color.copy(routeColor);
          route.label.className = `solar-route-label ${latest.status}${catalog ? ' catalog' : ''}${unobserved ? ' unobserved' : ''}`;
          route.label.textContent = catalog
            ? unobserved ? 'CAPABILITY · StarRocks → RustFS · 写回未观察' : 'LOGICAL · RustFS → StarRocks · Iceberg 外表读取 · 流量未计量'
            : `${latest.status === 'failed' ? latest.throughput > 0 ? 'PARTIAL FAILURE · ' : 'FAILED · ' : latest.status === 'paused' ? 'PAUSED · ' : ''}${latest.label} · ${formatEventRate(latest.throughput)} · P95 ${latest.latency}ms`;
        }
        const isActive = selected === route.source.id || selected === route.target.id;
        const targetActive = (selected ? (isActive ? 1 : .035) : presenting ? .72 : .58) * (unobserved ? .65 : 1);
        route.active = reduceEffects ? targetActive : THREE.MathUtils.damp(route.active, targetActive, 5, delta);
        route.line.material.uniforms.uActive.value = route.active;
        route.line.material.uniforms.uTime.value = flowTime;
        const sourcePosition = route.source.group.position;
        const targetPosition = route.target.group.position;
        tempVector.subVectors(targetPosition, sourcePosition);
        const distance = tempVector.length();
        tempVector.normalize();
        route.curve.v0.copy(sourcePosition).addScaledVector(tempVector, route.source.planetRadius * route.source.group.scale.x * 1.65);
        route.curve.v3.copy(targetPosition).addScaledVector(tempVector, -route.target.planetRadius * route.target.group.scale.x * 1.65);
        tempVectorB.set(-tempVector.z, 0, tempVector.x).normalize().multiplyScalar(Math.min(1.15, distance * .12));
        tempVectorC.copy(route.curve.v0).lerp(route.curve.v3, .34);
        route.curve.v1.copy(tempVectorC).add(tempVectorB);
        route.curve.v1.y += distance * .19 + .5;
        tempVectorC.copy(route.curve.v0).lerp(route.curve.v3, .66);
        route.curve.v2.copy(tempVectorC).add(tempVectorB);
        route.curve.v2.y += distance * .19 + .5;
        const segments = route.positions.length / 3 - 1;
        for (let index = 0; index <= segments; index++) {
          route.curve.getPoint(index / segments, tempVectorC);
          route.positions[index * 3] = tempVectorC.x;
          route.positions[index * 3 + 1] = tempVectorC.y;
          route.positions[index * 3 + 2] = tempVectorC.z;
        }
        route.line.geometry.attributes.position.needsUpdate = true;
        route.arrow.visible = catalog && route.active > .04;
        if (route.arrow.visible) {
          route.arrow.position.copy(route.curve.getPoint(.55, tempVectorC));
          route.curve.getTangent(.55, tempVectorC).normalize();
          route.arrow.quaternion.setFromUnitVectors(visitorAxis, tempVectorC);
          route.arrow.material.opacity = route.active * (unobserved ? .4 : .85);
        }
        route.labelObject.visible = catalog ? Boolean(selected && isActive) : (Boolean(selected) && isActive) || latest.status !== 'running' || !flowing;
        route.labelObject.position.copy(route.curve.getPoint(catalog ? (unobserved ? .28 : .38) : .5, tempVectorC));
        route.labelObject.position.y += catalog ? (unobserved ? -.12 : .28) : .18;
        route.packets.forEach((packet, packetIndex) => {
          packet.visible = flowing && packetIndex < route.density && route.active > .08;
          if (!packet.visible) return;
          const progress = (packetIndex / route.density + flowTime * .075) % 1;
          route.curve.getPoint(progress, packet.position);
          const endpointFade = Math.min(1, progress * 12, (1 - progress) * 12);
          packet.scale.setScalar((.65 + route.active * .4) * endpointFade);
        });
      });

      if (transition) {
        const progress = animationProgress(transition.startedAt, transition.duration * 1000, now);
        const eased = cameraEase(progress, transition.home);
        currentTarget.lerpVectors(transition.startTarget, transition.endTarget, eased);
        const radius = THREE.MathUtils.lerp(transition.start.radius, transition.end.radius, eased) + Math.sin(Math.PI * eased) * Math.min(1.6, transition.start.radius * .07);
        const phi = THREE.MathUtils.lerp(transition.start.phi, transition.end.phi, eased);
        const theta = cameraTheta(transition.start.theta, transition.end.theta, eased, transition.thetaArc);
        relative.setFromSphericalCoords(radius, phi, theta);
        camera.position.copy(currentTarget).add(relative);
        camera.fov = THREE.MathUtils.lerp(transition.startFov, transition.endFov, eased) + Math.sin(Math.PI * eased) * 1.1;
        camera.updateProjectionMatrix();
        controls.target.copy(currentTarget);
        camera.lookAt(currentTarget);
        needsRender = true;
        if (progress >= 1) {
          if (transition.home) {
            lastCameraDuration = Math.max(0, now - transition.startedAt);
            performance.mark('lakeview:home-camera-complete');
            performance.measure('lakeview:home-camera-duration', 'lakeview:home-request', 'lakeview:home-camera-complete');
            window.dispatchEvent(new CustomEvent('lakeview:home-camera-complete', { detail: { duration: lastCameraDuration } }));
          }
          transition = null;
          controls.enabled = true;
          controls.update();
        }
      } else {
        const controlsChanged = controls.update();
        needsRender ||= controlsChanged;
      }

      scene.updateMatrixWorld();
      camera.updateMatrixWorld();
      planets.forEach((planet) => {
        tempVector.setFromMatrixPosition(planet.logo.matrixWorld).applyMatrix4(camera.matrixWorldInverse);
        const depth = Math.max(.1, -tempVector.z);
        const pixelsPerUnit = element.clientHeight / (2 * Math.tan(THREE.MathUtils.degToRad(camera.fov / 2)) * depth);
        const sizeScale = planet.planetRadius * (presenting ? 1.2 : 1.12);
        let logoSize = THREE.MathUtils.clamp(sizeScale * planet.group.scale.x * pixelsPerUnit, 24, presenting ? 96 : 88);
        if (logoReturn) {
          planet.logoTo = getOverviewLogoSize(planet);
          logoSize = returningLogoSize(planet.logoFrom, planet.logoTo, logoReturn.startedAt, logoReturn.duration, now);
        }
        planet.logoSize = logoSize;
        planet.logoImage.style.width = `${logoSize}px`;
        planet.logoImage.style.height = `${logoSize}px`;
      });
      if (logoReturn && now - logoReturn.startedAt >= logoReturn.duration) {
        lastLogoDuration = Math.max(0, now - logoReturn.startedAt);
        performance.mark('lakeview:home-logo-complete');
        performance.measure('lakeview:home-logo-duration', 'lakeview:home-request', 'lakeview:home-logo-complete');
        window.dispatchEvent(new CustomEvent('lakeview:home-logo-complete', { detail: { duration: lastLogoDuration } }));
        logoReturn = null;
      }

      if (motionRunning || needsRender || focusChanging || transition || logoReturn || warmupFrames > 0) {
        composer.render();
        labels.render(scene, camera);
        needsRender = false;
        warmupFrames = Math.max(0, warmupFrames - 1);
      }
      if (debugPanel && now - lastDebugAt >= 100) {
        lastDebugAt = now;
        const cameraMs = transition ? now - transition.startedAt : lastCameraDuration;
        const logoMs = logoReturn ? now - logoReturn.startedAt : lastLogoDuration;
        debugPanel.textContent = [
          `ANIMATION DIAGNOSTICS · ${selectedRef.current ?? 'OVERVIEW'} · ${pausedRef.current ? 'PAUSED' : 'MOTION'}`,
          `FPS ${(1000 / Math.max(1, frameMs)).toFixed(1)} · FRAME ${frameMs.toFixed(1)}ms`,
          `CAMERA ${transition ? `RUNNING ${cameraMs?.toFixed(0)}ms` : `IDLE · LAST ${lastCameraDuration?.toFixed(0) ?? '—'}ms`}`,
          `LOGO   ${logoReturn ? `RETURN ${logoMs?.toFixed(0)}ms` : `IDLE · LAST ${lastLogoDuration?.toFixed(0) ?? '—'}ms`}`,
          ...planets.map((planet) => `${planet.id.toUpperCase()} ${planet.logoSize.toFixed(1)}px → ${planet.logoTo.toFixed(1)}px`),
        ].join('\n');
      }
      animation = requestAnimationFrame(animate);
    };
    animation = requestAnimationFrame(animate);

    return () => {
      cancelAnimationFrame(animation);
      observer.disconnect();
      motionQuery.removeEventListener('change', onMotionChange);
      controls.removeEventListener('start', onControlsStart);
      controls.dispose();
      renderer.domElement.removeEventListener('pointerdown', onPointerDown);
      renderer.domElement.removeEventListener('pointerup', onPointerUp);
      renderer.domElement.removeEventListener('pointermove', onPointerMove);
      renderer.domElement.removeEventListener('pointerleave', onPointerLeave);
      renderer.domElement.removeEventListener('webglcontextlost', onContextLost);
      renderer.domElement.removeEventListener('webglcontextrestored', onContextRestored);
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
      geometries.add(arrowGeometry);
      geometries.add(onlineMoonGeometry);
      geometries.add(offlineMoonGeometry);
      geometries.forEach((geometry) => geometry.dispose());
      materials.forEach((material) => material.dispose());
      textures.forEach((texture) => texture.dispose());
      bloom.dispose();
      composer.dispose();
      renderer.dispose();
      renderer.domElement.remove();
      labels.domElement.remove();
      tooltip.remove();
      debugPanel?.remove();
    };
  }, [serviceLayout, routeLayout]);

  return <div className="solar-webgl" ref={host} tabIndex={0} aria-label="太阳系交互区：数字键 1 至 3 聚焦行星，0 返回全景">{error && <SolarSystemFallback services={services} ingestThroughput={ingestThroughput} telemetry={telemetry} telemetryScale={telemetryScale} windowSeconds={windowSeconds} traffic={traffic} alerts={alerts} selectedId={selectedId} paused={paused} onSelect={onSelect} onHome={onHome} />}</div>;
}

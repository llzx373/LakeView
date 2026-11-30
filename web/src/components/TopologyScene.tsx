import { useEffect, useRef, useState } from 'react';
import * as THREE from 'three';
import { OrbitControls } from 'three/addons/controls/OrbitControls.js';
import { CSS2DObject, CSS2DRenderer } from 'three/addons/renderers/CSS2DRenderer.js';
import type { Service } from '../types';

interface TopologyNode {
  id: string;
  name: string;
  subtitle: string;
  position: [number, number, number];
  color: string;
  service?: string;
}

const nodes: TopologyNode[] = [
  { id: 'postgres', name: 'PostgreSQL', subtitle: 'CDC SOURCE', position: [-4.2, 0.25, 0.5], color: '#62a9ff' },
  { id: 'kafka', name: 'Kafka', subtitle: 'EVENT STREAM', position: [-2.65, 1.95, -0.8], color: '#a890ff' },
  { id: 'flink', name: 'Flink', subtitle: 'STREAM COMPUTE', position: [-0.2, 2.25, -1.1], color: '#76f4d4', service: 'flink' },
  { id: 'iceberg', name: 'Iceberg', subtitle: 'TABLE FORMAT', position: [2.7, 1.65, -0.4], color: '#81d8ff', service: 'iceberg' },
  { id: 'rustfs', name: 'RustFS', subtitle: 'OBJECT STORAGE', position: [3.4, -1.3, 0.6], color: '#ffb978', service: 'rustfs' },
  { id: 'starrocks', name: 'StarRocks', subtitle: 'REALTIME OLAP', position: [-2.65, -1.75, 0.8], color: '#7cf5ca', service: 'starrocks' },
];

function randomGenerator(seed: number) {
  let value = seed;
  return () => {
    value = (value * 16807) % 2147483647;
    return (value - 1) / 2147483646;
  };
}

export default function TopologyScene({ services, throughput, onService, onExplore }: { services: Service[]; throughput: string; onService: (service: Service) => void; onExplore: () => void }) {
  const host = useRef<HTMLDivElement>(null);
  const servicesRef = useRef(services);
  const throughputRef = useRef(throughput);
  const onServiceRef = useRef(onService);
  const onExploreRef = useRef(onExplore);
  const [error, setError] = useState(false);
  servicesRef.current = services;
  throughputRef.current = throughput;
  onServiceRef.current = onService;
  onExploreRef.current = onExplore;

  useEffect(() => {
    const element = host.current;
    if (!element) return;
    let renderer: THREE.WebGLRenderer;
    try {
      renderer = new THREE.WebGLRenderer({ antialias: true, alpha: true, powerPreference: 'high-performance' });
    } catch {
      setError(true);
      return;
    }
    const scene = new THREE.Scene();
    const camera = new THREE.PerspectiveCamera(43, 1, 0.1, 100);
    camera.position.set(0, 0.6, 10.5);
    renderer.setPixelRatio(Math.min(window.devicePixelRatio, 1.5));
    renderer.setClearColor(0x000000, 0);
    renderer.outputColorSpace = THREE.SRGBColorSpace;
    renderer.toneMapping = THREE.ACESFilmicToneMapping;
    renderer.toneMappingExposure = 1.1;
    renderer.domElement.setAttribute('aria-label', '可旋转的三维数据链路引力场');
    element.appendChild(renderer.domElement);

    const labels = new CSS2DRenderer();
    labels.domElement.style.position = 'absolute';
    labels.domElement.style.inset = '0';
    labels.domElement.style.pointerEvents = 'none';
    element.appendChild(labels.domElement);

    const controls = new OrbitControls(camera, renderer.domElement);
    controls.enableDamping = true;
    controls.dampingFactor = 0.055;
    controls.enablePan = false;
    controls.minDistance = 8.5;
    controls.maxDistance = 14;
    controls.minPolarAngle = Math.PI * 0.28;
    controls.maxPolarAngle = Math.PI * 0.67;
    controls.autoRotate = true;
    controls.autoRotateSpeed = 0.18;

    scene.add(new THREE.AmbientLight(0x98c8c2, 1.1));
    const directional = new THREE.DirectionalLight(0xb6fff0, 2.2);
    directional.position.set(4, 7, 5);
    scene.add(directional);
    const coreLight = new THREE.PointLight(0x68f5d4, 12, 8);
    scene.add(coreLight);

    const random = randomGenerator(42);
    const starPositions = new Float32Array(700 * 3);
    for (let i = 0; i < 700; i++) {
      starPositions[i * 3] = (random() - 0.5) * 22;
      starPositions[i * 3 + 1] = (random() - 0.5) * 12;
      starPositions[i * 3 + 2] = (random() - 0.5) * 12 - 2;
    }
    const starsGeometry = new THREE.BufferGeometry();
    starsGeometry.setAttribute('position', new THREE.BufferAttribute(starPositions, 3));
    const stars = new THREE.Points(starsGeometry, new THREE.PointsMaterial({ color: '#75bfc4', size: 0.022, transparent: true, opacity: 0.55, sizeAttenuation: true, depthWrite: false }));
    scene.add(stars);

    const core = new THREE.Group();
    const coreSphere = new THREE.Mesh(
      new THREE.SphereGeometry(1.16, 48, 48),
      new THREE.MeshStandardMaterial({ color: '#09252b', emissive: '#063c3c', emissiveIntensity: 0.7, metalness: 0.72, roughness: 0.3, transparent: true, opacity: 0.94 }),
    );
    core.add(coreSphere);
    const gridSphere = new THREE.Mesh(
      new THREE.SphereGeometry(1.175, 24, 16),
      new THREE.MeshBasicMaterial({ color: '#73f7da', wireframe: true, transparent: true, opacity: 0.12 }),
    );
    core.add(gridSphere);
    const equator = new THREE.Mesh(new THREE.TorusGeometry(1.19, 0.013, 8, 160), new THREE.MeshBasicMaterial({ color: '#a1ffea', transparent: true, opacity: 0.9 }));
    equator.rotation.x = Math.PI / 2;
    core.add(equator);
    const meridian = new THREE.Mesh(new THREE.TorusGeometry(1.2, 0.008, 8, 160), new THREE.MeshBasicMaterial({ color: '#4bbcff', transparent: true, opacity: 0.45 }));
    meridian.rotation.set(0.5, 0.4, 0.2);
    core.add(meridian);
    core.add(new THREE.Mesh(new THREE.IcosahedronGeometry(0.48, 2), new THREE.MeshBasicMaterial({ color: '#84ffe1', wireframe: true, transparent: true, opacity: 0.32 })));
    scene.add(core);

    const coreLabel = document.createElement('div');
    coreLabel.className = 'core-label';
    coreLabel.innerHTML = `<span>LAKE CORE</span><strong>${throughputRef.current}K</strong><small>EVENTS / SECOND</small>`;
    const coreValue = coreLabel.querySelector('strong');
    let displayedThroughput = throughputRef.current;
    const coreLabelObject = new CSS2DObject(coreLabel);
    coreLabelObject.position.set(0, -0.05, 1.2);
    scene.add(coreLabelObject);

    const rings = new THREE.Group();
    [1.58, 1.86, 2.15].forEach((radius, index) => {
      const ring = new THREE.Mesh(
        new THREE.TorusGeometry(radius, index === 1 ? 0.012 : 0.006, 6, 180),
        new THREE.MeshBasicMaterial({ color: index === 2 ? '#558cff' : '#5be0c7', transparent: true, opacity: 0.22 - index * 0.025 }),
      );
      ring.rotation.set(Math.PI / 2 + index * 0.17, index * 0.24, 0);
      rings.add(ring);
    });
    rings.rotation.set(0.12, 0, -0.12);
    scene.add(rings);

    const nodeGroups = new Map<string, THREE.Group>();
    const packets: Array<{ mesh: THREE.Mesh; curve: THREE.QuadraticBezierCurve3; offset: number; reverse: boolean }> = [];
    nodes.forEach((node, index) => {
      const end = new THREE.Vector3(...node.position);
      const angle = Math.atan2(end.z, end.x);
      const start = new THREE.Vector3(Math.cos(angle) * 1.05, end.y * 0.18, Math.sin(angle) * 1.05);
      const middle = start.clone().lerp(end, 0.52);
      middle.y += index % 2 === 0 ? 0.5 : -0.35;
      middle.z -= 0.55;
      const curve = new THREE.QuadraticBezierCurve3(start, middle, end);
      const geometry = new THREE.BufferGeometry().setFromPoints(curve.getPoints(48));
      scene.add(new THREE.Line(geometry, new THREE.LineBasicMaterial({ color: node.color, transparent: true, opacity: 0.24 })));
      for (let packet = 0; packet < 3; packet++) {
        const mesh = new THREE.Mesh(new THREE.SphereGeometry(0.035, 8, 8), new THREE.MeshBasicMaterial({ color: node.color, toneMapped: false }));
        scene.add(mesh);
        packets.push({ mesh, curve, offset: packet / 3 + index * 0.08, reverse: index > 3 });
      }

      const group = new THREE.Group();
      group.position.copy(end);
      const material = new THREE.MeshStandardMaterial({ color: '#0c2028', emissive: node.color, emissiveIntensity: 0.55, metalness: 0.8, roughness: 0.25 });
      group.add(new THREE.Mesh(new THREE.IcosahedronGeometry(0.24, 1), material));
      const outer = new THREE.Mesh(new THREE.TorusGeometry(0.39, 0.012, 6, 48), new THREE.MeshBasicMaterial({ color: node.color, transparent: true, opacity: 0.55 }));
      outer.rotation.x = Math.PI / 2;
      group.add(outer);
      const inner = new THREE.Mesh(new THREE.TorusGeometry(0.32, 0.006, 6, 48), new THREE.MeshBasicMaterial({ color: node.color, transparent: true, opacity: 0.35 }));
      inner.rotation.set(0.3, 0.5, 0);
      group.add(inner);
      scene.add(group);
      nodeGroups.set(node.id, group);

      const button = document.createElement('button');
      button.className = 'topology-node-label';
      button.style.setProperty('--node-color', node.color);
      button.style.pointerEvents = 'auto';
      button.setAttribute('aria-label', `查看 ${node.name} 节点`);
      button.innerHTML = `<span class="node-glyph"></span><span><strong>${node.name}</strong><small>${node.subtitle}</small></span><i></i>`;
      const openService = () => {
        if (!node.service) {
          onExploreRef.current();
          return;
        }
        const service = servicesRef.current.find((item) => item.id === node.service);
        if (service) onServiceRef.current(service);
      };
      button.addEventListener('click', openService);
      button.addEventListener('pointerenter', () => { material.emissiveIntensity = 1.5; });
      button.addEventListener('pointerleave', () => { material.emissiveIntensity = 0.55; });
      const label = new CSS2DObject(button);
      label.position.set(0, -0.64, 0);
      group.add(label);
    });

    const resize = () => {
      const width = element.clientWidth;
      const height = element.clientHeight;
      if (!width || !height) return;
      camera.aspect = width / height;
      camera.updateProjectionMatrix();
      renderer.setSize(width, height);
      labels.setSize(width, height);
    };
    const observer = new ResizeObserver(resize);
    observer.observe(element);
    resize();

    let animation = 0;
    const started = performance.now();
    let previous = started;
    const animate = (now: number) => {
      const elapsed = (now - started) / 1000;
      const delta = Math.min(0.05, (now - previous) / 1000);
      previous = now;
      if (displayedThroughput !== throughputRef.current && coreValue) {
        displayedThroughput = throughputRef.current;
        coreValue.textContent = `${displayedThroughput}K`;
      }
      core.rotation.y += delta * 0.1;
      core.position.y = Math.sin(elapsed * 0.6) * 0.06;
      rings.rotation.z += delta * 0.035;
      stars.rotation.y = elapsed * 0.008;
      nodeGroups.forEach((group) => { group.rotation.y = elapsed * 0.35; });
      packets.forEach((packet) => {
        let t = (elapsed * 0.12 + packet.offset) % 1;
        if (packet.reverse) t = 1 - t;
        packet.mesh.position.copy(packet.curve.getPoint(t));
        packet.mesh.scale.setScalar(0.65 + Math.sin(t * Math.PI) * 0.7);
      });
      controls.update();
      renderer.render(scene, camera);
      labels.render(scene, camera);
      animation = requestAnimationFrame(animate);
    };
    animation = requestAnimationFrame(animate);

    return () => {
      cancelAnimationFrame(animation);
      observer.disconnect();
      controls.dispose();
      const geometries = new Set<THREE.BufferGeometry>();
      const materials = new Set<THREE.Material>();
      scene.traverse((object) => {
        if (object instanceof THREE.Mesh || object instanceof THREE.Line || object instanceof THREE.Points) {
          geometries.add(object.geometry);
          const values = Array.isArray(object.material) ? object.material : [object.material];
          values.forEach((material) => materials.add(material));
        }
      });
      geometries.forEach((geometry) => geometry.dispose());
      materials.forEach((material) => material.dispose());
      renderer.dispose();
      renderer.domElement.remove();
      labels.domElement.remove();
    };
  }, []);

  return <div className="topology-canvas" ref={host}>{error && <div className="webgl-fallback">当前浏览器未启用 WebGL · 数据链路仍在后台运行</div>}</div>;
}

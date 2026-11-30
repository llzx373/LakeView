import { useEffect, useRef, useState } from 'react';
import * as THREE from 'three';
import { OrbitControls } from 'three/addons/controls/OrbitControls.js';
import { CSS2DObject, CSS2DRenderer } from 'three/addons/renderers/CSS2DRenderer.js';
import type { Metric, Service } from '../../types';
import SolarSystemFallback from './SolarSystemFallback';

interface PlanetRuntime {
  id: string;
  group: THREE.Group;
  sphere: THREE.Mesh<THREE.SphereGeometry, THREE.MeshPhysicalMaterial>;
  radius: number;
  angleOffset: number;
  speed: number;
  focus: number;
  label: HTMLButtonElement;
  labelObject: CSS2DObject;
  health: HTMLElement;
  orbitMaterial: THREE.LineBasicMaterial;
  satellites: Array<{
    pivot: THREE.Group;
    material: THREE.MeshStandardMaterial;
    orbitMaterial: THREE.LineBasicMaterial;
    labelObject: CSS2DObject;
    offset: number;
    speed: number;
  }>;
}

const planetColors: Record<string, string> = {
  flink: '#56c9dc',
  starrocks: '#9183e9',
  rustfs: '#efa95f',
};

function randomGenerator(seed: number) {
  let value = seed;
  return () => {
    value = (value * 16807) % 2147483647;
    return (value - 1) / 2147483646;
  };
}

function orbitGeometry(radius: number, flatten = .64) {
  const points = Array.from({ length: 160 }, (_, index) => {
    const angle = index / 160 * Math.PI * 2;
    return new THREE.Vector3(Math.cos(angle) * radius, 0, Math.sin(angle) * radius * flatten);
  });
  return new THREE.BufferGeometry().setFromPoints(points);
}

export default function SolarSystemScene({ services, metrics, selectedId, paused, onSelect }: { services: Service[]; metrics: Metric[]; selectedId: string | null; paused: boolean; onSelect: (id: string) => void }) {
  const host = useRef<HTMLDivElement>(null);
  const servicesRef = useRef(services);
  const metricsRef = useRef(metrics);
  const selectedRef = useRef(selectedId);
  const pausedRef = useRef(paused);
  const onSelectRef = useRef(onSelect);
  const [error, setError] = useState(false);
  const serviceLayout = services.map((service) => `${service.id}:${service.nodes}`).join('|');
  servicesRef.current = services;
  metricsRef.current = metrics;
  selectedRef.current = selectedId;
  pausedRef.current = paused;
  onSelectRef.current = onSelect;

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

    const reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
    const scene = new THREE.Scene();
    scene.fog = new THREE.FogExp2('#edf3fc', .014);
    const camera = new THREE.PerspectiveCamera(42, 1, .1, 100);
    camera.position.set(0, 7.2, 14.8);
    renderer.setPixelRatio(Math.min(window.devicePixelRatio, 1.5));
    renderer.setClearColor(0x000000, 0);
    renderer.outputColorSpace = THREE.SRGBColorSpace;
    renderer.toneMapping = THREE.ACESFilmicToneMapping;
    renderer.toneMappingExposure = 1.18;
    renderer.domElement.setAttribute('aria-label', '可旋转的太阳系集群视图。使用行星按钮进入集群详情。');
    element.appendChild(renderer.domElement);

    const labels = new CSS2DRenderer();
    labels.domElement.style.position = 'absolute';
    labels.domElement.style.inset = '0';
    labels.domElement.style.pointerEvents = 'none';
    element.appendChild(labels.domElement);

    const controls = new OrbitControls(camera, renderer.domElement);
    controls.enableDamping = !reducedMotion;
    controls.dampingFactor = .065;
    controls.enablePan = false;
    controls.minDistance = 9;
    controls.maxDistance = 21;
    controls.minPolarAngle = Math.PI * .19;
    controls.maxPolarAngle = Math.PI * .48;
    controls.autoRotate = false;

    scene.add(new THREE.HemisphereLight(0xffffff, 0xb9c9e6, 2.4));
    const keyLight = new THREE.DirectionalLight(0xffffff, 3.3);
    keyLight.position.set(-4, 8, 7);
    scene.add(keyLight);
    const fillLight = new THREE.DirectionalLight(0xb7c8ff, 1.4);
    fillLight.position.set(7, 2, -5);
    scene.add(fillLight);
    const coreLight = new THREE.PointLight(0xffd690, 20, 11);
    coreLight.position.set(0, 1, 1);
    scene.add(coreLight);

    const random = randomGenerator(73);
    const starPositions = new Float32Array(520 * 3);
    for (let index = 0; index < 520; index++) {
      starPositions[index * 3] = (random() - .5) * 34;
      starPositions[index * 3 + 1] = (random() - .5) * 17;
      starPositions[index * 3 + 2] = (random() - .5) * 24 - 3;
    }
    const starsGeometry = new THREE.BufferGeometry();
    starsGeometry.setAttribute('position', new THREE.BufferAttribute(starPositions, 3));
    const stars = new THREE.Points(starsGeometry, new THREE.PointsMaterial({ color: '#8499c1', size: .025, transparent: true, opacity: .28, depthWrite: false }));
    scene.add(stars);

    const core = new THREE.Group();
    const sun = new THREE.Mesh(
      new THREE.SphereGeometry(1.25, 64, 64),
      new THREE.MeshPhysicalMaterial({ color: '#ffdf96', emissive: '#ffc768', emissiveIntensity: .3, roughness: .24, metalness: .02, clearcoat: 1, clearcoatRoughness: .18 }),
    );
    core.add(sun);
    const sunInner = new THREE.Mesh(new THREE.SphereGeometry(1.08, 48, 48), new THREE.MeshBasicMaterial({ color: '#fff2c2', transparent: true, opacity: .5 }));
    core.add(sunInner);
    [1.43, 1.55].forEach((radius, index) => {
      const glow = new THREE.Mesh(new THREE.SphereGeometry(radius, 40, 40), new THREE.MeshBasicMaterial({ color: index ? '#ffe5a9' : '#fff3cb', transparent: true, opacity: index ? .035 : .07, depthWrite: false, side: THREE.BackSide }));
      core.add(glow);
    });
    const coreRings = new THREE.Group();
    [1.58, 1.82].forEach((radius, index) => {
      const ring = new THREE.Mesh(new THREE.TorusGeometry(radius, index ? .008 : .014, 8, 160), new THREE.MeshBasicMaterial({ color: index ? '#b7a77b' : '#e2ad53', transparent: true, opacity: index ? .25 : .5 }));
      ring.rotation.set(Math.PI / 2 + index * .2, index * .22, -.12);
      coreRings.add(ring);
    });
    const panelGeometry = new THREE.BoxGeometry(.14, .035, .24);
    const panelMaterial = new THREE.MeshStandardMaterial({ color: '#e5b761', metalness: .5, roughness: .35 });
    for (let index = 0; index < 20; index++) {
      const angle = index / 20 * Math.PI * 2;
      const panel = new THREE.Mesh(panelGeometry, panelMaterial);
      panel.position.set(Math.cos(angle) * 1.72, 0, Math.sin(angle) * 1.72);
      panel.rotation.y = -angle;
      coreRings.add(panel);
    }
    coreRings.rotation.x = .24;
    core.add(coreRings);
    scene.add(core);

    const coreLabel = document.createElement('div');
    coreLabel.className = 'solar-core-label';
    coreLabel.innerHTML = '<span class="solar-core-name">LAKE CORE</span><strong class="solar-core-value"></strong><small class="solar-core-unit"></small><div class="solar-core-metrics"></div>';
    const coreValue = coreLabel.querySelector<HTMLElement>('.solar-core-value');
    const coreUnit = coreLabel.querySelector<HTMLElement>('.solar-core-unit');
    const coreMetrics = coreLabel.querySelector<HTMLElement>('.solar-core-metrics');
    const secondaryLabels = [0, 1, 2].map(() => {
      const wrapper = document.createElement('span');
      const label = document.createElement('small');
      const value = document.createElement('b');
      wrapper.append(label, value);
      coreMetrics?.appendChild(wrapper);
      return { label, value };
    });
    const coreLabelObject = new CSS2DObject(coreLabel);
    coreLabelObject.position.set(0, 0, 1.32);
    core.add(coreLabelObject);

    const planets: PlanetRuntime[] = [];
    const planetMeshes: THREE.Mesh[] = [];
    const currentServices = servicesRef.current;
    currentServices.forEach((service, index) => {
      const color = planetColors[service.id] ?? '#6f8fe0';
      const radius = 3.8 + index * 1.55;
      const orbitMaterial = new THREE.LineBasicMaterial({ color: '#98a9ca', transparent: true, opacity: .24 - index * .025 });
      const orbit = new THREE.LineLoop(orbitGeometry(radius), orbitMaterial);
      orbit.rotation.z = (index - 1) * .035;
      scene.add(orbit);

      const group = new THREE.Group();
      const material = new THREE.MeshPhysicalMaterial({ color, emissive: color, emissiveIntensity: .08, roughness: .27, metalness: .08, clearcoat: 1, clearcoatRoughness: .2, transparent: true, opacity: 1 });
      const planetRadius = .56 + Math.min(service.nodes, 6) * .018;
      const sphere = new THREE.Mesh(new THREE.SphereGeometry(planetRadius, 48, 48), material);
      sphere.userData.serviceId = service.id;
      group.add(sphere);
      planetMeshes.push(sphere);
      const atmosphere = new THREE.Mesh(new THREE.SphereGeometry(planetRadius * 1.1, 32, 32), new THREE.MeshBasicMaterial({ color, transparent: true, opacity: .065, side: THREE.BackSide, depthWrite: false }));
      group.add(atmosphere);
      const equator = new THREE.Mesh(new THREE.TorusGeometry(planetRadius * 1.12, .009, 6, 80), new THREE.MeshBasicMaterial({ color, transparent: true, opacity: .5 }));
      equator.rotation.set(Math.PI / 2 + .18, .1, .2);
      group.add(equator);
      scene.add(group);

      const label = document.createElement('button');
      label.className = `solar-planet-label ${service.id}`;
      label.style.setProperty('--planet-color', color);
      label.style.pointerEvents = 'auto';
      label.setAttribute('aria-label', `展开 ${service.name} 集群`);
      const copy = document.createElement('span');
      const name = document.createElement('strong');
      name.textContent = service.name;
      const role = document.createElement('small');
      role.textContent = service.role;
      const health = document.createElement('b');
      health.className = 'planet-health';
      copy.append(name, role, health);
      label.append(copy);
      label.addEventListener('click', () => onSelectRef.current(service.id));
      label.addEventListener('pointerenter', () => { material.emissiveIntensity = .3; });
      label.addEventListener('pointerleave', () => { material.emissiveIntensity = .08; });
      const labelObject = new CSS2DObject(label);
      labelObject.position.set(0, -.92, 0);
      group.add(labelObject);

      const runtime: PlanetRuntime = {
        id: service.id,
        group,
        sphere,
        radius,
        angleOffset: [.35, 2.45, 4.4][index % 3],
        speed: [.018, .013, .01][index % 3],
        focus: 0,
        label,
        labelObject,
        health,
        orbitMaterial,
        satellites: [],
      };

      for (let nodeIndex = 0; nodeIndex < service.nodes; nodeIndex++) {
        const satelliteRadius = .9 + Math.floor(nodeIndex / 3) * .22;
        const satelliteOrbitMaterial = new THREE.LineBasicMaterial({ color, transparent: true, opacity: .18 });
        const satelliteOrbit = new THREE.LineLoop(orbitGeometry(satelliteRadius, .82), satelliteOrbitMaterial);
        satelliteOrbit.rotation.x = .28 + nodeIndex * .13;
        group.add(satelliteOrbit);
        const pivot = new THREE.Group();
        pivot.rotation.x = .28 + nodeIndex * .13;
        group.add(pivot);
        const moonMaterial = new THREE.MeshStandardMaterial({ color: '#ffffff', emissive: color, emissiveIntensity: .15, roughness: .4, metalness: .2 });
        const moon = new THREE.Mesh(new THREE.SphereGeometry(.095, 18, 18), moonMaterial);
        moon.position.set(satelliteRadius, 0, 0);
        pivot.add(moon);
        const satelliteLabel = document.createElement('span');
        satelliteLabel.className = 'solar-satellite-label';
        satelliteLabel.textContent = service.id === 'flink' ? (nodeIndex === 0 ? 'JobManager' : `TaskManager ${nodeIndex}`) : service.id === 'starrocks' ? (nodeIndex === 0 ? 'FE' : `BE ${nodeIndex}`) : `Node ${nodeIndex + 1}`;
        const satelliteLabelObject = new CSS2DObject(satelliteLabel);
        satelliteLabelObject.visible = false;
        satelliteLabelObject.position.set(0, .19, 0);
        moon.add(satelliteLabelObject);
        runtime.satellites.push({ pivot, material: moonMaterial, orbitMaterial: satelliteOrbitMaterial, labelObject: satelliteLabelObject, offset: nodeIndex / Math.max(1, service.nodes) * Math.PI * 2, speed: .18 + nodeIndex * .025 });
      }
      planets.push(runtime);
    });

    const raycaster = new THREE.Raycaster();
    const pointer = new THREE.Vector2();
    let pointerStart = { x: 0, y: 0 };
    const hitPlanet = (event: PointerEvent) => {
      const rect = renderer.domElement.getBoundingClientRect();
      pointer.set((event.clientX - rect.left) / rect.width * 2 - 1, -(event.clientY - rect.top) / rect.height * 2 + 1);
      raycaster.setFromCamera(pointer, camera);
      return raycaster.intersectObjects(planetMeshes, false)[0]?.object.userData.serviceId as string | undefined;
    };
    const onPointerDown = (event: PointerEvent) => { pointerStart = { x: event.clientX, y: event.clientY }; };
    const onPointerUp = (event: PointerEvent) => {
      if (Math.hypot(event.clientX - pointerStart.x, event.clientY - pointerStart.y) > 6) return;
      const id = hitPlanet(event);
      if (id) onSelectRef.current(id);
    };
    const onPointerMove = (event: PointerEvent) => {
      renderer.domElement.style.cursor = hitPlanet(event) ? 'pointer' : 'grab';
    };
    renderer.domElement.addEventListener('pointerdown', onPointerDown);
    renderer.domElement.addEventListener('pointerup', onPointerUp);
    renderer.domElement.addEventListener('pointermove', onPointerMove);

    let needsRender = true;
    const resize = () => {
      const width = element.clientWidth;
      const height = element.clientHeight;
      if (!width || !height) return;
      camera.aspect = width / height;
      camera.updateProjectionMatrix();
      renderer.setSize(width, height);
      labels.setSize(width, height);
      needsRender = true;
    };
    const observer = new ResizeObserver(resize);
    observer.observe(element);
    resize();

    let animation = 0;
    let orbitTime = 0;
    let systemFocus = selectedRef.current ? 1 : 0;
    let previous = performance.now();
    let metricSignature = '';
    const focusPosition = new THREE.Vector3(-1.75, .2, 2.5);
    const orbitalPosition = new THREE.Vector3();
    const corePosition = new THREE.Vector3();
    const animate = (now: number) => {
      const delta = Math.min(.05, (now - previous) / 1000);
      previous = now;
      if (document.hidden) {
        animation = requestAnimationFrame(animate);
        return;
      }
      if (!pausedRef.current && !reducedMotion) orbitTime += delta;
      const selected = selectedRef.current;
      systemFocus = reducedMotion ? (selected ? 1 : 0) : THREE.MathUtils.damp(systemFocus, selected ? 1 : 0, 5.5, delta);
      let focusChanging = Math.abs(systemFocus - (selected ? 1 : 0)) > .002;

      const currentMetrics = metricsRef.current;
      const nextSignature = currentMetrics.map((metric) => `${metric.id}:${metric.value}:${metric.unit}`).join('|');
      if (nextSignature !== metricSignature) {
        metricSignature = nextSignature;
        if (coreValue) coreValue.textContent = currentMetrics[0]?.value ?? '—';
        if (coreUnit) coreUnit.textContent = currentMetrics[0]?.unit ?? '';
        secondaryLabels.forEach((elements, index) => {
          const metric = currentMetrics[index + 1];
          elements.label.textContent = metric?.label ?? '';
          elements.value.textContent = metric ? `${metric.value} ${metric.unit}` : '—';
        });
      }

      corePosition.set(-4.1 * systemFocus, 1.25 * systemFocus, -2 * systemFocus);
      core.position.copy(corePosition);
      core.scale.setScalar(1 - systemFocus * .28);
      coreLabel.style.opacity = String(1 - systemFocus * .82);
      if (!pausedRef.current && !reducedMotion) {
        sun.rotation.y += delta * .07;
        coreRings.rotation.z += delta * .025;
        stars.rotation.y += delta * .002;
      }

      planets.forEach((planet, index) => {
        const latest = servicesRef.current.find((service) => service.id === planet.id);
        const isSelected = selected === planet.id;
        planet.focus = reducedMotion ? (isSelected ? 1 : 0) : THREE.MathUtils.damp(planet.focus, isSelected ? 1 : 0, 6, delta);
        focusChanging ||= Math.abs(planet.focus - (isSelected ? 1 : 0)) > .002;
        const angle = planet.angleOffset + orbitTime * planet.speed;
        orbitalPosition.set(Math.cos(angle) * planet.radius, Math.sin(angle * 1.4 + index) * .25, Math.sin(angle) * planet.radius * .64);
        planet.group.position.lerpVectors(orbitalPosition, focusPosition, planet.focus);
        planet.group.scale.setScalar(1 + planet.focus * .72);
        planet.sphere.rotation.y = orbitTime * .08;
        const dimmed = selected && !isSelected;
        planet.sphere.material.opacity = dimmed ? .26 : 1;
        planet.orbitMaterial.opacity = dimmed ? .06 : .24 - index * .025;
        planet.label.classList.toggle('selected', isSelected);
        planet.labelObject.position.y = -.92 - planet.focus * .45;
        planet.label.style.opacity = dimmed ? '.35' : '1';
        planet.health.textContent = latest ? `${latest.healthyNodes} / ${latest.nodes} 节点 · ${latest.cpu}% CPU` : '';
        planet.satellites.forEach((satellite, nodeIndex) => {
          satellite.pivot.rotation.y = satellite.offset + orbitTime * satellite.speed;
          satellite.orbitMaterial.opacity = isSelected ? .5 : .16;
          satellite.labelObject.visible = isSelected && planet.focus > .55;
          const online = latest ? nodeIndex < latest.healthyNodes : false;
          satellite.material.color.set(online ? '#ffffff' : '#aab4c5');
          satellite.material.emissiveIntensity = online ? .18 : 0;
        });
      });
      camera.zoom = 1 + systemFocus * .12;
      camera.updateProjectionMatrix();
      const controlsChanged = controls.update();
      if (!pausedRef.current || controlsChanged || needsRender || focusChanging || reducedMotion) {
        renderer.render(scene, camera);
        labels.render(scene, camera);
        needsRender = false;
      }
      animation = requestAnimationFrame(animate);
    };
    animation = requestAnimationFrame(animate);

    return () => {
      cancelAnimationFrame(animation);
      observer.disconnect();
      controls.dispose();
      renderer.domElement.removeEventListener('pointerdown', onPointerDown);
      renderer.domElement.removeEventListener('pointerup', onPointerUp);
      renderer.domElement.removeEventListener('pointermove', onPointerMove);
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
  }, [serviceLayout]);

  return <div className="solar-webgl" ref={host}>{error && <SolarSystemFallback services={services} metrics={metrics} selectedId={selectedId} onSelect={onSelect} />}</div>;
}

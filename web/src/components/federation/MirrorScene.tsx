import { useEffect, useRef, useState } from 'react';
import * as THREE from 'three';
import { OrbitControls } from 'three/addons/controls/OrbitControls.js';
import { CSS2DObject, CSS2DRenderer } from 'three/addons/renderers/CSS2DRenderer.js';
import type { FederationConnection } from '../../types';
import { getMappingStatusLabel } from '../../federation';
import { useTheme } from '../../theme/ThemeProvider';

export type MirrorLayer = 'discovery' | 'schema' | 'snapshot' | 'access';

interface SceneController {
  select: (id?: string) => void;
  setLayer: (layer: MirrorLayer) => void;
}

export default function MirrorScene({ connection, selectedMappingId, layer, onSelectMapping }: {
  connection: FederationConnection;
  selectedMappingId?: string;
  layer: MirrorLayer;
  onSelectMapping: (id: string) => void;
}) {
  const mount = useRef<HTMLDivElement>(null);
  const controller = useRef<SceneController | null>(null);
  const selectionCallback = useRef(onSelectMapping);
  const [failed, setFailed] = useState(false);
  const { theme } = useTheme();
  const mappingSignature = connection.mappings.map((mapping) => `${mapping.id}:${mapping.status}:${mapping.remoteName}:${mapping.localName}`).join('|');

  useEffect(() => {
    selectionCallback.current = onSelectMapping;
  }, [onSelectMapping]);

  useEffect(() => {
    const container = mount.current;
    if (!container) return;
    setFailed(false);
    let renderer: THREE.WebGLRenderer;
    try {
      renderer = new THREE.WebGLRenderer({ antialias: true, alpha: true, powerPreference: 'high-performance' });
    } catch {
      setFailed(true);
      return;
    }
    renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1, 1.75));
    renderer.outputColorSpace = THREE.SRGBColorSpace;
    renderer.toneMapping = THREE.ACESFilmicToneMapping;
    renderer.toneMappingExposure = theme === 'helios' ? 1.08 : .92;
    renderer.domElement.setAttribute('aria-hidden', 'true');
    renderer.domElement.className = 'mirror-webgl-canvas';
    container.appendChild(renderer.domElement);

    const labels = new CSS2DRenderer();
    labels.domElement.className = 'mirror-label-layer';
    labels.domElement.setAttribute('aria-label', '三维对象映射标签');
    container.appendChild(labels.domElement);

    const scene = new THREE.Scene();
    const camera = new THREE.PerspectiveCamera(40, 1, .1, 100);
    camera.position.set(0, 3.6, 12.4);
    const controls = new OrbitControls(camera, renderer.domElement);
    controls.target.set(0, 0, 0);
    controls.enablePan = false;
    controls.enableDamping = false;
    controls.minDistance = 8;
    controls.maxDistance = 17;
    controls.minPolarAngle = Math.PI * .2;
    controls.maxPolarAngle = Math.PI * .72;

    const root = new THREE.Group();
    root.rotation.x = -.08;
    scene.add(root);
    const styles = getComputedStyle(container);
    const remoteColor = new THREE.Color(styles.getPropertyValue('--fed-remote').trim() || '#326fa8');
    const localColor = new THREE.Color(styles.getPropertyValue('--fed-local').trim() || '#6754c7');
    const syncColor = new THREE.Color(styles.getPropertyValue('--fed-sync').trim() || '#167d6a');
    const warningColor = new THREE.Color(styles.getPropertyValue('--fed-warning').trim() || '#a86110');
    const dangerColor = new THREE.Color(styles.getPropertyValue('--fed-danger').trim() || '#c44454');
    const neutralColor = new THREE.Color(styles.getPropertyValue('--fed-scene-muted').trim() || '#8999a8');

    scene.add(new THREE.AmbientLight(0xffffff, theme === 'helios' ? 1.8 : 1.15));
    const keyLight = new THREE.DirectionalLight(0xffffff, 2.4);
    keyLight.position.set(-3, 6, 8);
    scene.add(keyLight);
    const remoteLight = new THREE.PointLight(remoteColor, 18, 15);
    remoteLight.position.set(-4, 1, 3);
    scene.add(remoteLight);
    const localLight = new THREE.PointLight(localColor, 16, 15);
    localLight.position.set(4, -1, 3);
    scene.add(localLight);

    const remoteGeometry = new THREE.IcosahedronGeometry(.3, 1);
    const localGeometry = new THREE.BoxGeometry(.46, .46, .46);
    const midpointGeometry = new THREE.OctahedronGeometry(.09, 0);
    const clickable: THREE.Mesh[] = [];
    const nodeMaterials = new Map<string, THREE.MeshPhysicalMaterial[]>();
    const lineMaterials = new Map<string, THREE.Material[]>();
    const labelElements = new Map<string, HTMLButtonElement[]>();
    const labelCleanups: Array<() => void> = [];
    const membraneMaterials: Array<{ material: THREE.MeshBasicMaterial; border: THREE.LineBasicMaterial; index: number }> = [];
    const mappings = connection.mappings.slice(0, 6);

    for (let index = 0; index < 3; index++) {
      const geometry = new THREE.PlaneGeometry(2.25, Math.max(4.8, mappings.length * 1.2));
      const material = new THREE.MeshBasicMaterial({ color: syncColor, transparent: true, opacity: .025, side: THREE.DoubleSide, depthWrite: false });
      const plane = new THREE.Mesh(geometry, material);
      plane.position.z = -.34 + index * .34;
      root.add(plane);
      const edges = new THREE.EdgesGeometry(geometry);
      const border = new THREE.LineBasicMaterial({ color: syncColor, transparent: true, opacity: .12 });
      const outline = new THREE.LineSegments(edges, border);
      outline.position.copy(plane.position);
      root.add(outline);
      membraneMaterials.push({ material, border, index });
    }

    const gridPoints: THREE.Vector3[] = [];
    for (let index = -2; index <= 2; index++) {
      gridPoints.push(new THREE.Vector3(index * .42, -2.4, .37), new THREE.Vector3(index * .42, 2.4, .37));
    }
    for (let index = -4; index <= 4; index++) {
      gridPoints.push(new THREE.Vector3(-1.05, index * .55, .37), new THREE.Vector3(1.05, index * .55, .37));
    }
    const gridGeometry = new THREE.BufferGeometry().setFromPoints(gridPoints);
    const gridMaterial = new THREE.LineBasicMaterial({ color: syncColor, transparent: true, opacity: .12 });
    root.add(new THREE.LineSegments(gridGeometry, gridMaterial));

    const createLabel = (mappingId: string, name: string, side: 'remote' | 'local') => {
      const element = document.createElement('button');
      element.type = 'button';
      element.className = `mirror-scene-label ${side}`;
      element.textContent = name.length > 34 ? `…${name.slice(-33)}` : name;
      const mapping = connection.mappings.find((item) => item.id === mappingId)!;
      element.setAttribute('aria-label', `${side === 'remote' ? '远端' : '本地'} ${name}，${getMappingStatusLabel(mapping.status)}`);
      element.setAttribute('aria-pressed', String(mappingId === selectedMappingId));
      const select = () => selectionCallback.current(mappingId);
      element.addEventListener('click', select);
      labelCleanups.push(() => { element.removeEventListener('click', select); element.remove(); });
      return element;
    };

    mappings.forEach((mapping, index) => {
      const y = (index - (mappings.length - 1) / 2) * 1.18;
      const z = Math.sin(index * 1.7) * .22;
      const remoteMaterial = new THREE.MeshPhysicalMaterial({ color: remoteColor, emissive: remoteColor, emissiveIntensity: .1, roughness: .18, metalness: .08, transparent: true, opacity: .82 });
      const localMaterial = new THREE.MeshPhysicalMaterial({ color: localColor, emissive: localColor, emissiveIntensity: .08, roughness: .26, metalness: .12, transparent: true, opacity: .84 });
      const remote = new THREE.Mesh(remoteGeometry, remoteMaterial);
      remote.position.set(-3.65, y, z);
      remote.rotation.set(index * .3, index * .45, 0);
      remote.userData.mappingId = mapping.id;
      const local = new THREE.Mesh(localGeometry, localMaterial);
      local.position.set(3.65, y, -z);
      local.rotation.set(.25, Math.PI * .25 + index * .25, 0);
      local.userData.mappingId = mapping.id;
      root.add(remote, local);
      clickable.push(remote, local);
      nodeMaterials.set(mapping.id, [remoteMaterial, localMaterial]);

      const color = mapping.status === 'synced' ? syncColor : mapping.status === 'drifted' || mapping.status === 'pending' ? warningColor : mapping.status === 'error' ? dangerColor : neutralColor;
      const curve = new THREE.CubicBezierCurve3(
        new THREE.Vector3(-3.35, y, z),
        new THREE.Vector3(-1.3, y + .28, 1.05),
        new THREE.Vector3(1.3, y - .28, 1.05),
        new THREE.Vector3(3.35, y, -z),
      );
      const lineMaterial = mapping.status === 'synced'
        ? new THREE.LineBasicMaterial({ color, transparent: true, opacity: .5 })
        : new THREE.LineDashedMaterial({ color, transparent: true, opacity: .58, dashSize: mapping.status === 'pending' ? .08 : .2, gapSize: mapping.status === 'pending' ? .16 : .12 });
      const line = new THREE.Line(new THREE.BufferGeometry().setFromPoints(curve.getPoints(64)), lineMaterial);
      if (lineMaterial instanceof THREE.LineDashedMaterial) line.computeLineDistances();
      root.add(line);
      const midpointMaterial = new THREE.MeshBasicMaterial({ color, transparent: true, opacity: .75 });
      const midpoint = new THREE.Mesh(midpointGeometry, midpointMaterial);
      midpoint.position.copy(curve.getPoint(.5));
      midpoint.userData.mappingId = mapping.id;
      root.add(midpoint);
      clickable.push(midpoint);
      lineMaterials.set(mapping.id, [lineMaterial, midpointMaterial]);

      const remoteLabel = createLabel(mapping.id, mapping.remoteName, 'remote');
      const remoteLabelObject = new CSS2DObject(remoteLabel);
      remoteLabelObject.position.set(-3.65, y + .48, z);
      root.add(remoteLabelObject);
      const localLabel = createLabel(mapping.id, mapping.localName, 'local');
      const localLabelObject = new CSS2DObject(localLabel);
      localLabelObject.position.set(3.65, y + .48, -z);
      root.add(localLabelObject);
      labelElements.set(mapping.id, [remoteLabel, localLabel]);
    });

    const render = () => {
      const width = Math.max(1, container.clientWidth);
      const height = Math.max(1, container.clientHeight);
      renderer.setSize(width, height, false);
      labels.setSize(width, height);
      camera.aspect = width / height;
      camera.updateProjectionMatrix();
      renderer.render(scene, camera);
      labels.render(scene, camera);
    };
    controls.addEventListener('change', render);
    const resizeObserver = new ResizeObserver(render);
    resizeObserver.observe(container);

    const raycaster = new THREE.Raycaster();
    const pointer = new THREE.Vector2();
    const pick = (event: MouseEvent) => {
      const bounds = renderer.domElement.getBoundingClientRect();
      pointer.set((event.clientX - bounds.left) / bounds.width * 2 - 1, -(event.clientY - bounds.top) / bounds.height * 2 + 1);
      raycaster.setFromCamera(pointer, camera);
      const hit = raycaster.intersectObjects(clickable, false)[0];
      const id = hit?.object.userData.mappingId as string | undefined;
      if (id) selectionCallback.current(id);
    };
    renderer.domElement.addEventListener('click', pick);
    const contextLost = (event: Event) => { event.preventDefault(); setFailed(true); };
    renderer.domElement.addEventListener('webglcontextlost', contextLost);

    const applySelection = (id?: string) => {
      clickable.forEach((mesh) => {
        const selected = mesh.userData.mappingId === id;
        mesh.scale.setScalar(selected ? 1.28 : 1);
      });
      nodeMaterials.forEach((materials, mappingId) => materials.forEach((material) => {
        material.opacity = !id || mappingId === id ? .9 : .28;
        material.emissiveIntensity = mappingId === id ? .36 : .08;
      }));
      lineMaterials.forEach((materials, mappingId) => materials.forEach((material) => { material.opacity = mappingId === id ? .95 : id ? .12 : .5; }));
      labelElements.forEach((elements, mappingId) => elements.forEach((element) => {
        element.classList.toggle('selected', mappingId === id);
        element.classList.toggle('muted', Boolean(id) && mappingId !== id);
        element.setAttribute('aria-pressed', String(mappingId === id));
      }));
      render();
    };
    const applyLayer = (nextLayer: MirrorLayer) => {
      const active = nextLayer === 'discovery' ? 0 : nextLayer === 'schema' ? 1 : 2;
      membraneMaterials.forEach(({ material, border, index }) => {
        material.opacity = index === active ? .13 : .018;
        border.opacity = index === active ? .65 : .08;
      });
      render();
    };
    controller.current = { select: applySelection, setLayer: applyLayer };
    applySelection(selectedMappingId);
    applyLayer(layer);
    render();

    return () => {
      controller.current = null;
      resizeObserver.disconnect();
      controls.removeEventListener('change', render);
      controls.dispose();
      renderer.domElement.removeEventListener('click', pick);
      renderer.domElement.removeEventListener('webglcontextlost', contextLost);
      labelCleanups.forEach((cleanup) => cleanup());
      const geometries = new Set<THREE.BufferGeometry>();
      const materials = new Set<THREE.Material>();
      scene.traverse((object) => {
        if (object instanceof THREE.Mesh || object instanceof THREE.Line || object instanceof THREE.LineSegments) {
          geometries.add(object.geometry);
          const objectMaterials = Array.isArray(object.material) ? object.material : [object.material];
          objectMaterials.forEach((material) => materials.add(material));
        }
      });
      geometries.forEach((geometry) => geometry.dispose());
      materials.forEach((material) => material.dispose());
      renderer.dispose();
      renderer.domElement.remove();
      labels.domElement.remove();
    };
  }, [connection.id, mappingSignature, theme]);

  useEffect(() => { controller.current?.select(selectedMappingId); }, [selectedMappingId, connection.id, mappingSignature]);
  useEffect(() => { controller.current?.setLayer(layer); }, [layer, connection.id, mappingSignature]);

  return <div className="mirror-scene-shell">
    <div className="mirror-scene" ref={mount} aria-label={`${connection.name} 双界映射场景`} />
    {failed && <div className="mirror-scene-fallback" role="status"><strong>三维场景不可用</strong><span>对象映射、状态和操作仍可在下方清单中完成。</span></div>}
    <div className="mirror-scene-axis" aria-hidden="true"><span>REMOTE / 远端定义</span><i /><span>LOCAL / 本地映射</span></div>
  </div>;
}
